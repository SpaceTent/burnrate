package activity

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ConsumeHook consumes one provider lifecycle payload and stores only its
// allowlisted metadata.
func ConsumeHook(provider string, r *bufio.Reader) error {
	in, err := ReadHookInput(r)
	if err != nil {
		return err
	}
	return RecordHook(provider, in)
}

// HookEvent is the small, allowlisted record persisted by the provider hook.
// Prompt/response bodies, tool arguments and results are intentionally absent.
type HookEvent struct {
	Provider     string    `json:"provider"`
	Event        string    `json:"event"`
	SessionID    string    `json:"session_id"`
	Workspace    string    `json:"workspace"`
	Tool         string    `json:"tool,omitempty"`
	Notification string    `json:"notification,omitempty"`
	At           time.Time `json:"at"`
}

type hookInput struct {
	Event        string
	SessionID    string
	CWD          string
	Tool         string
	Notification string
}

// ReadHookInput walks the input JSON and skips every value not on the allowlist.
// This prevents prompt text from being decoded or written to the event store.
func ReadHookInput(r *bufio.Reader) (hookInput, error) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return hookInput{}, err
	}
	if tok != json.Delim('{') {
		return hookInput{}, fmt.Errorf("hook input must be a JSON object")
	}
	var in hookInput
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return in, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return in, fmt.Errorf("invalid JSON key")
		}
		switch key {
		case "hook_event_name", "hookEventName", "event":
			err = dec.Decode(&in.Event)
		case "session_id", "sessionId", "sessionID":
			err = dec.Decode(&in.SessionID)
		case "cwd", "workingDirectory":
			err = dec.Decode(&in.CWD)
		case "tool_name", "toolName":
			err = dec.Decode(&in.Tool)
		case "notification_type", "notificationType", "notification_subtype":
			err = dec.Decode(&in.Notification)
		default:
			err = skipJSONValue(dec)
		}
		if err != nil {
			return in, err
		}
	}
	_, err = dec.Token()
	return in, err
}

func skipJSONValue(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		for dec.More() {
			if _, err := dec.Token(); err != nil {
				return err
			}
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
}

// RecordHook records one lifecycle event. It deliberately returns errors to
// the caller only for diagnostics; the agent-facing command always exits zero.
func RecordHook(provider string, in hookInput) error {
	if in.Event == "" || in.SessionID == "" {
		return fmt.Errorf("hook event is missing event or session id")
	}
	workspace := ""
	if in.CWD != "" {
		workspace = filepath.Base(filepath.Clean(in.CWD))
	}
	event := HookEvent{Provider: provider, Event: in.Event, SessionID: in.SessionID, Workspace: workspace, Tool: cleanTitle(in.Tool), Notification: cleanTitle(in.Notification), At: time.Now().UTC()}
	line, err := json.Marshal(event)
	if err != nil {
		return err
	}
	path, err := EventLogPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// EventLogPath is where lifecycle hooks append their events.
func EventLogPath() (string, error) {
	dir, err := SupportDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "events.jsonl"), nil
}

func readHookActivity(now time.Time) (map[string][]Task, map[string]int, error) {
	path, err := EventLogPath()
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string][]Task{}, map[string]int{}, nil
		}
		return nil, nil, err
	}
	defer f.Close()
	latest := make(map[string]HookEvent)
	recent := make(map[string]map[string]struct{})
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 4096), 64*1024)
	for s.Scan() {
		var e HookEvent
		if json.Unmarshal(s.Bytes(), &e) != nil || e.SessionID == "" || e.Provider == "" {
			continue
		}
		if !e.At.IsZero() && now.Sub(e.At) <= 24*time.Hour && !e.At.After(now.Add(time.Minute)) {
			if recent[e.Provider] == nil {
				recent[e.Provider] = make(map[string]struct{})
			}
			recent[e.Provider][e.SessionID] = struct{}{}
		}
		// Informational notifications (auth_success and similar) say nothing
		// about whether the session is working, so they must not replace the
		// state set by the lifecycle event before them.
		if hookState(e) == "UNKNOWN" {
			continue
		}
		key := e.Provider + "/" + e.SessionID
		if old, ok := latest[key]; !ok || e.At.After(old.At) {
			latest[key] = e
		}
	}
	if err := s.Err(); err != nil {
		return nil, nil, err
	}
	byProvider := map[string][]Task{}
	counts := make(map[string]int, len(recent))
	for provider, sessions := range recent {
		counts[provider] = len(sessions)
	}
	for _, e := range latest {
		state := hookState(e)
		if state == "ENDED" || now.Sub(e.At) > 24*time.Hour {
			continue
		}
		// Hooks bracket a turn: UserPromptSubmit opens it and Stop closes it, so
		// silence mid-turn (a long Bash command, extended thinking) still means
		// Claude is working. The window only exists so a crashed or killed
		// session that never sent Stop eventually ages out of the running count.
		if now.Sub(e.At) > HookActiveWindow {
			switch state {
			case "ACTIVE", "APPROVAL", "INPUT", "READY":
				state = "RECENT"
			}
		}
		title := e.Workspace
		if title == "" {
			title = "Agent session"
		}
		byProvider[e.Provider] = append(byProvider[e.Provider], Task{ProviderID: e.Provider, SessionID: e.SessionID, Title: title, State: state, UpdatedAt: e.At})
	}
	for key, tasks := range byProvider {
		byProvider[key] = newest(tasks)
	}
	return byProvider, counts, nil
}

func hookState(e HookEvent) string {
	switch strings.ToLower(e.Event) {
	case "sessionstart":
		return "READY"
	case "userpromptsubmit":
		return "ACTIVE"
	case "pretooluse":
		if strings.EqualFold(e.Tool, "AskUserQuestion") || strings.EqualFold(e.Tool, "ExitPlanMode") {
			return "INPUT"
		}
		return "ACTIVE"
	case "posttooluse", "posttoolusefailure", "posttoolbatch", "permissiondenied", "elicitationresult":
		return "ACTIVE"
	case "permissionrequest":
		return "APPROVAL"
	case "notification":
		n := strings.ToLower(e.Notification)
		if strings.Contains(n, "permission") {
			return "APPROVAL"
		}
		// idle_prompt fires after a turn has finished and Claude is waiting
		// for the next prompt: the session is not running.
		if strings.Contains(n, "idle") || strings.Contains(n, "complete") {
			return "DONE"
		}
		if strings.Contains(n, "elicitation") || strings.Contains(n, "input") {
			return "INPUT"
		}
		return "UNKNOWN"
	case "elicitation":
		return "INPUT"
	case "stop":
		return "DONE"
	case "stopfailure":
		return "FAILED"
	case "sessionend", "sessionended":
		return "ENDED"
	default:
		return "UNKNOWN"
	}
}
