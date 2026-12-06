package activity

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// QuotaUsage contains the most used quota window read directly from a provider.
type QuotaUsage struct {
	UsedPercent float64
	Window      string
	Available   bool
	Err         string
	// Windows holds each rate-limit window's used percentage, keyed by
	// Window5H or WindowWeek, when the provider reports them separately.
	Windows map[string]float64
	// Resets holds when each window's usage resets, keyed like Windows and
	// also by Window for the most used window.
	Resets map[string]time.Time
	// Lengths holds each window's full duration when the provider reports
	// it; Window5H and WindowWeek otherwise default to 5 hours and 7 days.
	Lengths map[string]time.Duration
}

// ExpectedPercent is the even-pace usage for a window at now: the share of
// the window that has elapsed. Being above it means burning faster than the
// window allows (e.g. 50% is on pace halfway through a 7-day window).
func (u QuotaUsage) ExpectedPercent(window string, now time.Time) (float64, bool) {
	if !u.Available {
		return 0, false
	}
	reset, ok := u.Resets[window]
	if !ok || reset.IsZero() {
		return 0, false
	}
	length := u.Lengths[window]
	if length <= 0 {
		switch window {
		case Window5H:
			length = 5 * time.Hour
		case WindowWeek:
			length = 7 * 24 * time.Hour
		default:
			return 0, false
		}
	}
	remaining := min(max(reset.Sub(now), 0), length)
	return float64(length-remaining) / float64(length) * 100, true
}

// OverBurnRate reports whether usage in a window is ahead of even pace.
func (u QuotaUsage) OverBurnRate(window string, used float64, now time.Time) bool {
	expected, ok := u.ExpectedPercent(window, now)
	return ok && used > expected
}

// Quota window keys used in QuotaUsage.Windows.
const (
	Window5H   = "5 HOUR"
	WindowWeek = "WEEK"
)

// WindowPercent returns the used percentage for one rate-limit window.
func (u QuotaUsage) WindowPercent(window string) (float64, bool) {
	if !u.Available {
		return 0, false
	}
	v, ok := u.Windows[window]
	return v, ok
}

func clampWindows(windows map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(windows))
	for k, v := range windows {
		out[k] = clampPercent(v)
	}
	return out
}

const quotaCacheTTL = time.Minute

var quotaCache struct {
	sync.Mutex
	at     time.Time
	values map[string]QuotaUsage
}

// ReadQuotaUsage reads the signed-in provider sessions directly. The brief
// cache keeps the quota endpoints from being polled at the live-task interval.
func ReadQuotaUsage(ctx context.Context) map[string]QuotaUsage {
	quotaCache.Lock()
	defer quotaCache.Unlock()
	if time.Since(quotaCache.at) < quotaCacheTTL && quotaCache.values != nil {
		return cloneQuota(quotaCache.values)
	}

	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	values := make(map[string]QuotaUsage, 3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, read := range []func(context.Context) (string, QuotaUsage){readGrokQuota, readClaudeQuota, readCodexQuota} {
		wg.Add(1)
		go func(read func(context.Context) (string, QuotaUsage)) {
			defer wg.Done()
			id, usage := read(ctx)
			mu.Lock()
			values[id] = usage
			mu.Unlock()
		}(read)
	}
	wg.Wait()
	quotaCache.at = time.Now()
	quotaCache.values = values
	return cloneQuota(values)
}

func cloneQuota(src map[string]QuotaUsage) map[string]QuotaUsage {
	out := make(map[string]QuotaUsage, len(src))
	for id, usage := range src {
		out[id] = usage
	}
	return out
}

func quotaClient() *http.Client { return &http.Client{Timeout: 5 * time.Second} }

func getQuota(ctx context.Context, url string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := quotaClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

func readGrokQuota(ctx context.Context) (string, QuotaUsage) {
	usage := QuotaUsage{}
	token, err := grokAccessToken()
	if err != nil {
		usage.Err = err.Error()
		return "grok", usage
	}
	body, err := getQuota(ctx, "https://cli-chat-proxy.grok.com/v1/billing?format=credits", map[string]string{
		"Authorization":    "Bearer " + token,
		"x-xai-token-auth": "xai-grok-cli",
		"Accept":           "application/json",
		"User-Agent":       "BurnRate",
	})
	if err != nil {
		usage.Err = err.Error()
		return "grok", usage
	}
	percent, window, start, resetAt, ok := parseGrokUsage(body)
	if !ok {
		usage.Err = "Grok did not return a usage percentage"
		return "grok", usage
	}
	usage = QuotaUsage{UsedPercent: clampPercent(percent), Window: window, Available: true, Resets: map[string]time.Time{}, Lengths: map[string]time.Duration{}}
	keys := []string{window}
	if strings.Contains(window, "WEEK") {
		usage.Windows = map[string]float64{WindowWeek: usage.UsedPercent}
		keys = append(keys, WindowWeek)
	}
	for _, key := range keys {
		if !resetAt.IsZero() {
			usage.Resets[key] = resetAt
			if !start.IsZero() && resetAt.After(start) {
				usage.Lengths[key] = resetAt.Sub(start)
			}
		}
	}
	return "grok", usage
}

func grokAccessToken() (string, error) {
	home, _ := os.UserHomeDir()
	paths := []string{filepath.Join(home, ".grok", "auth.json"), filepath.Join(home, ".config", "grok", "auth.json")}
	type candidate struct {
		token   string
		expires time.Time
	}
	var live, expired []candidate
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var root map[string]any
		if json.Unmarshal(data, &root) != nil {
			continue
		}
		for _, field := range []string{"access_token", "accessToken", "token", "api_key"} {
			if token, _ := root[field].(string); token != "" {
				return token, nil
			}
		}
		for _, raw := range root {
			entry, _ := raw.(map[string]any)
			token, _ := entry["key"].(string)
			if token == "" {
				continue
			}
			expires, _ := entry["expires_at"].(string)
			parsed, _ := time.Parse(time.RFC3339Nano, expires)
			item := candidate{token: token, expires: parsed}
			if parsed.IsZero() || parsed.After(time.Now()) {
				live = append(live, item)
			} else {
				expired = append(expired, item)
			}
		}
	}
	if len(live) > 0 {
		return live[0].token, nil
	}
	if len(expired) > 0 {
		return expired[0].token, nil
	}
	return "", fmt.Errorf("Grok CLI sign-in not found")
}

// parseGrokUsage returns the used percentage, the period name and the
// current period's start and end (zero when not reported).
func parseGrokUsage(data []byte) (float64, string, time.Time, time.Time, bool) {
	var body struct {
		Config struct {
			CreditUsagePercent *float64 `json:"creditUsagePercent"`
			MonthlyLimit       struct {
				Val *float64 `json:"val"`
			} `json:"monthlyLimit"`
			Used struct {
				Val *float64 `json:"val"`
			} `json:"used"`
			CurrentPeriod struct {
				Type  string `json:"type"`
				Start string `json:"start"`
				End   string `json:"end"`
			} `json:"currentPeriod"`
			ProductUsage []struct {
				Product      string  `json:"product"`
				UsagePercent float64 `json:"usagePercent"`
			} `json:"productUsage"`
		} `json:"config"`
	}
	if json.Unmarshal(data, &body) != nil {
		return 0, "", time.Time{}, time.Time{}, false
	}
	window := strings.TrimPrefix(strings.ToUpper(body.Config.CurrentPeriod.Type), "USAGE_PERIOD_TYPE_")
	if window == "" {
		window = "USAGE"
	}
	start := parseResetTime(body.Config.CurrentPeriod.Start)
	resetAt := parseResetTime(body.Config.CurrentPeriod.End)
	if body.Config.CreditUsagePercent != nil {
		return *body.Config.CreditUsagePercent, window, start, resetAt, true
	}
	if body.Config.MonthlyLimit.Val != nil && *body.Config.MonthlyLimit.Val > 0 && body.Config.Used.Val != nil {
		return *body.Config.Used.Val / *body.Config.MonthlyLimit.Val * 100, window, start, resetAt, true
	}
	var max float64
	found := false
	for _, product := range body.Config.ProductUsage {
		if !found || product.UsagePercent > max {
			max, found = product.UsagePercent, true
		}
	}
	return max, window, start, resetAt, found
}

// parseResetTime reads an RFC 3339 timestamp, returning zero when absent.
func parseResetTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

func readClaudeQuota(ctx context.Context) (string, QuotaUsage) {
	usage := QuotaUsage{}
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", "Claude Code-credentials", "-w")
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	data, err := cmd.Output()
	if err != nil {
		return readClaudeWebQuota(ctx)
	}
	var root map[string]any
	if json.Unmarshal(bytesTrimSpace(data), &root) != nil {
		return readClaudeWebQuota(ctx)
	}
	oauth, _ := root["claudeAiOauth"].(map[string]any)
	token, _ := oauth["accessToken"].(string)
	if token == "" {
		token, _ = root["accessToken"].(string)
	}
	if token == "" {
		return readClaudeWebQuota(ctx)
	}
	body, err := getQuota(ctx, "https://api.anthropic.com/api/oauth/usage", map[string]string{
		"Authorization":  "Bearer " + token,
		"Accept":         "application/json",
		"anthropic-beta": "oauth-2025-04-20",
		"User-Agent":     "claude-code/2.1.0",
	})
	if err != nil {
		usage.Err = err.Error()
		return "claude", usage
	}
	percent, window, windows, resets, ok := parseClaudeUsage(body)
	if !ok {
		usage.Err = "Claude did not return a usage percentage"
		return "claude", usage
	}
	return "claude", QuotaUsage{UsedPercent: clampPercent(percent), Window: window, Available: true, Windows: clampWindows(windows), Resets: resets}
}

// readClaudeWebQuota uses the Claude desktop app or browser session when a
// Claude Code OAuth sign-in is not present. Cookie databases are copied before
// querying so an open browser's SQLite files are never modified.
func readClaudeWebQuota(ctx context.Context) (string, QuotaUsage) {
	usage := QuotaUsage{Err: "Claude sign-in not found; sign in to Claude Code or the Claude app"}
	home, _ := os.UserHomeDir()
	base := filepath.Join(home, "Library", "Application Support")
	sources := []struct{ path, keychain string }{
		{filepath.Join(base, "Claude", "Cookies"), "Claude Safe Storage"},
		{filepath.Join(base, "Google", "Chrome", "Default", "Network", "Cookies"), "Chrome Safe Storage"},
		{filepath.Join(base, "Microsoft Edge", "Default", "Network", "Cookies"), "Microsoft Edge Safe Storage"},
		{filepath.Join(base, "BraveSoftware", "Brave-Browser", "Default", "Network", "Cookies"), "Brave Safe Storage"},
		{filepath.Join(base, "Arc", "User Data", "Default", "Network", "Cookies"), "Arc Safe Storage"},
	}
	for _, source := range sources {
		cookies, err := readClaudeChromiumCookies(ctx, source.path, source.keychain)
		if err != nil || cookies["sessionKey"] == "" {
			continue
		}
		cookieHeader := make([]string, 0, len(cookies))
		for _, name := range []string{"sessionKey", "lastActiveOrg", "cf_clearance", "__ssid", "anthropic-device-id", "routingHint"} {
			if value := cookies[name]; value != "" {
				cookieHeader = append(cookieHeader, name+"="+value)
			}
		}
		headers := map[string]string{"Cookie": strings.Join(cookieHeader, "; "), "User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Claude/1.0 Chrome/130 Safari/537.36", "Accept": "application/json"}
		orgID := cookies["lastActiveOrg"]
		if body, e := getQuota(ctx, "https://claude.ai/api/organizations", headers); e == nil {
			var orgs []struct {
				UUID string `json:"uuid"`
			}
			if json.Unmarshal(body, &orgs) == nil && len(orgs) > 0 {
				orgID = orgs[0].UUID
				for _, org := range orgs {
					if org.UUID == cookies["lastActiveOrg"] {
						orgID = org.UUID
						break
					}
				}
			}
		}
		if orgID == "" {
			continue
		}
		body, e := getQuota(ctx, "https://claude.ai/api/organizations/"+orgID+"/usage", headers)
		if e != nil {
			usage.Err = e.Error()
			continue
		}
		percent, window, windows, resets, ok := parseClaudeUsage(body)
		if !ok {
			usage.Err = "Claude did not return a usage percentage"
			continue
		}
		return "claude", QuotaUsage{UsedPercent: clampPercent(percent), Window: window, Available: true, Windows: clampWindows(windows), Resets: resets}
	}
	return "claude", usage
}

func readClaudeChromiumCookies(ctx context.Context, path, service string) (map[string]string, error) {
	password, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", service, "-w").Output()
	if err != nil {
		return nil, err
	}
	key := pbkdf2SHA1(bytesTrimSpace(password), []byte("saltysalt"), 1003, 16)
	tmp, err := os.MkdirTemp("", "burnrate-claude-cookies-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "cookies.db")
	if err := copyFile(path, copyPath); err != nil {
		return nil, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = copyFile(path+suffix, copyPath+suffix)
	}
	query := "select name, hex(encrypted_value) from cookies where (host_key = 'claude.ai' or host_key like '%.claude.ai') and name in ('sessionKey','lastActiveOrg','cf_clearance','__ssid','anthropic-device-id','routingHint')"
	out, err := exec.Command("/usr/bin/sqlite3", "-separator", "\t", copyPath, query).Output()
	if err != nil {
		return nil, err
	}
	versionOut, _ := exec.Command("/usr/bin/sqlite3", copyPath, "select value from meta where key='version'").Output()
	version, _ := strconv.Atoi(strings.TrimSpace(string(versionOut)))
	cookies := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		sealed, e := hex.DecodeString(parts[1])
		if e != nil || len(sealed) < 4 || string(sealed[:3]) != "v10" {
			continue
		}
		block, e := aes.NewCipher(key)
		if e != nil {
			continue
		}
		body := sealed[3:]
		if len(body) == 0 || len(body)%aes.BlockSize != 0 {
			continue
		}
		plain := make([]byte, len(body))
		cipher.NewCBCDecrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(plain, body)
		pad := int(plain[len(plain)-1])
		if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
			continue
		}
		plain = plain[:len(plain)-pad]
		if version >= 24 {
			if len(plain) < sha1.Size*2 {
				continue
			}
			plain = plain[sha1.Size:]
		}
		cookies[parts[0]] = string(plain)
	}
	return cookies, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func pbkdf2SHA1(password, salt []byte, iterations, keyLen int) []byte {
	key := make([]byte, 0, keyLen)
	for block := uint32(1); len(key) < keyLen; block++ {
		mac := hmac.New(sha1.New, password)
		_, _ = mac.Write(salt)
		_, _ = mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha1.New, password)
			_, _ = mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		key = append(key, t...)
	}
	return key[:keyLen]
}

func bytesTrimSpace(data []byte) []byte { return []byte(strings.TrimSpace(string(data))) }

func parseClaudeUsage(data []byte) (float64, string, map[string]float64, map[string]time.Time, bool) {
	type claudeWindow struct {
		Utilization *float64 `json:"utilization"`
		ResetsAt    string   `json:"resets_at"`
	}
	var body struct {
		FiveHour *claudeWindow `json:"five_hour"`
		SevenDay *claudeWindow `json:"seven_day"`
		Limits   []struct {
			Kind     string  `json:"kind"`
			Percent  float64 `json:"percent"`
			ResetsAt string  `json:"resets_at"`
		} `json:"limits"`
	}
	if json.Unmarshal(data, &body) != nil {
		return 0, "", nil, nil, false
	}
	var max float64
	window := ""
	found := false
	windows := map[string]float64{}
	resets := map[string]time.Time{}
	for _, w := range []struct {
		key string
		win *claudeWindow
	}{{Window5H, body.FiveHour}, {WindowWeek, body.SevenDay}} {
		if w.win == nil || w.win.Utilization == nil {
			continue
		}
		windows[w.key] = *w.win.Utilization
		if t := parseResetTime(w.win.ResetsAt); !t.IsZero() {
			resets[w.key] = t
		}
		if !found || *w.win.Utilization > max {
			max, window, found = *w.win.Utilization, w.key, true
		}
	}
	for _, limit := range body.Limits {
		if !found || limit.Percent > max {
			max, window, found = limit.Percent, limit.Kind, true
			if t := parseResetTime(limit.ResetsAt); !t.IsZero() {
				resets[limit.Kind] = t
			}
		}
	}
	return max, window, windows, resets, found
}

func readCodexQuota(ctx context.Context) (string, QuotaUsage) {
	usage := QuotaUsage{}
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil {
		usage.Err = "Codex sign-in not found"
		return "openai", usage
	}
	var auth struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
	}
	if json.Unmarshal(data, &auth) != nil || auth.Tokens.AccessToken == "" {
		usage.Err = "Codex sign-in not found"
		return "openai", usage
	}
	headers := map[string]string{
		"Authorization": "Bearer " + auth.Tokens.AccessToken,
		"Accept":        "application/json",
		"User-Agent":    "BurnRate",
	}
	if auth.Tokens.AccountID != "" {
		headers["ChatGPT-Account-Id"] = auth.Tokens.AccountID
	}
	body, err := getQuota(ctx, "https://chatgpt.com/backend-api/wham/usage", headers)
	if err != nil {
		usage.Err = err.Error()
		return "openai", usage
	}
	percent, window, windows, resets, lengths, ok := parseCodexUsage(body, time.Now())
	if !ok {
		usage.Err = "OpenAI did not return a usage percentage"
		return "openai", usage
	}
	return "openai", QuotaUsage{UsedPercent: clampPercent(percent), Window: window, Available: true, Windows: clampWindows(windows), Resets: resets, Lengths: lengths}
}

// parseCodexUsage reads the ChatGPT usage windows; now resolves the relative
// reset_after_seconds when an absolute reset_at is missing.
func parseCodexUsage(data []byte, now time.Time) (float64, string, map[string]float64, map[string]time.Time, map[string]time.Duration, bool) {
	type codexWindow struct {
		Used       *float64 `json:"used_percent"`
		Seconds    int      `json:"limit_window_seconds"`
		ResetAt    float64  `json:"reset_at"`
		ResetAfter float64  `json:"reset_after_seconds"`
	}
	var body struct {
		RateLimit struct {
			Primary   *codexWindow `json:"primary_window"`
			Secondary *codexWindow `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if json.Unmarshal(data, &body) != nil {
		return 0, "", nil, nil, nil, false
	}
	var max float64
	window := ""
	found := false
	windows := map[string]float64{}
	resets := map[string]time.Time{}
	lengths := map[string]time.Duration{}
	for _, item := range []*codexWindow{body.RateLimit.Primary, body.RateLimit.Secondary} {
		if item == nil || item.Used == nil {
			continue
		}
		kind := "USAGE"
		if item.Seconds >= 6*24*3600 {
			kind = WindowWeek
		} else if item.Seconds > 0 {
			kind = Window5H
		}
		if kind != "USAGE" {
			windows[kind] = *item.Used
		}
		if item.Seconds > 0 {
			lengths[kind] = time.Duration(item.Seconds) * time.Second
		}
		switch {
		case item.ResetAt > 0:
			resets[kind] = time.Unix(int64(item.ResetAt), 0)
		case item.ResetAfter > 0:
			resets[kind] = now.Add(time.Duration(item.ResetAfter) * time.Second)
		}
		if !found || *item.Used > max {
			max, window, found = *item.Used, kind, true
		}
	}
	return max, window, windows, resets, lengths, found
}

func clampPercent(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}
