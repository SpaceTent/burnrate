<p align="center"><img src="docs/logo.svg" width="128" alt="BurnRate logo: a flame inside a usage gauge"></p>

# BurnRate

Open-source macOS driver and live AI board for the **STREONOR Stream Controller S15** (`S15_2428`), a 15-key LCD macro pad.

BurnRate does two jobs:

1. **Live AI board.** A menu-bar app that turns the S15 into a status panel for your AI coding agents (Grok CLI, Claude Code and Codex): rate-limit usage, running tasks and token-usage sparklines, refreshed every 5 seconds to 5 minutes (10 seconds by default).
2. **Deck driver.** A command-line tool that sets key images and runs host-side actions (hotkeys, apps, URLs, shell, AppleScript) from a TOML file, without the official STREONOR app.

<p align="center"><img src="running.jpg" width="720" alt="BurnRate running on a STREONOR S15: rows for Grok, Claude and OpenAI showing provider logos, 5-hour and weekly usage percentages, running task counts and token-usage sparklines"></p>

> BurnRate is an independent project. It is not affiliated with or endorsed by STREONOR, Mirabox, Anthropic, OpenAI or xAI. Product names and logos belong to their owners.

## Requirements

- macOS on Apple silicon or Intel
- Go 1.22 or newer, with Xcode Command Line Tools (cgo is required for USB HID)
- [hidapi](https://github.com/libusb/hidapi): `brew install hidapi`
- A STREONOR S15. It enumerates as **HOTSPOTEKUSB HID DEMO** (`VID 0x1500` / `PID 0x3005`) and speaks the Mirabox "CRT" Stream Dock protocol.

**Quit the official STREONOR app first.** The S15's HID interface allows only one program at a time.

## Install

```bash
git clone https://github.com/SpaceTent/burnrate.git
cd burnrate
make dist            # builds dist/BurnRate.app (menu-bar app, no Dock icon)
open dist/BurnRate.app
```

For the command-line tool only:

```bash
make build           # builds ./burnrate
./burnrate --help
```

## Live AI board

Run `open dist/BurnRate.app` (or `./burnrate board`). A robot icon appears in the menu bar. Choose **Show live board** to open a window that mirrors the S15's 5×3 grid. Each row is one provider (Grok, Claude, OpenAI), and every change is pushed to the matching physical key.

Click any tile to choose what it shows:

| Tile | Shows |
|------|-------|
| Grok, Claude or OpenAI logo | Provider mark with its name in the corner |
| % usage | Highest current rate-limit usage for the row's provider |
| 5-hour % usage | Usage of the rolling 5-hour window (Claude, Codex) |
| Weekly % usage | Usage of the weekly window (Claude, Codex, Grok) |
| Tasks running | Number of agent sessions working right now |
| Tasks in last 24 hours | Sessions with activity in the last 24 hours |
| Token sparklines | Three stacked sparklines of tokens used in the last hour, day and week, each scaled to its own peak, with the total in the corner |
| Blank | A black key |

The default layout is:

| Row | 1 | 2 | 3 | 4 | 5 |
|-----|---|---|---|---|---|
| Grok | logo | blank | weekly % | running | sparklines |
| Claude | logo | 5-hour % | weekly % | running | sparklines |
| OpenAI | logo | 5-hour % | weekly % | running | sparklines |

Your choices are saved in `~/Library/Application Support/BurnRate/board.json`.

### Where the numbers come from

BurnRate reuses the sign-ins your agents already keep on this Mac. You don't need API keys.

| Data | Grok CLI | Claude Code | Codex |
|------|----------|-------------|-------|
| Rate-limit usage | `~/.grok/auth.json` → xAI billing endpoint | Keychain item `Claude Code-credentials`, or a signed-in Claude app or Chromium browser session → Anthropic usage endpoint | `~/.codex/auth.json` → ChatGPT usage endpoint |
| Token usage | `~/.grok/logs/unified.jsonl` | `~/.claude/projects/**/*.jsonl` | `~/.codex/sessions/**/*.jsonl` |
| Task state | session files and lifecycle hooks | session files and lifecycle hooks | session files and lifecycle hooks |

Notes:

- Usage endpoints are cached for one minute, and the board redraws every 10 seconds by default; change this with the **Refresh every** dropdown in the live board window.
- **Token counts** include input, cached input and output tokens, so they reflect the total processed by the model rather than billed tokens. Session logs are read incrementally, so each refresh parses only new lines.
- **The usage endpoints are undocumented.** They are what the providers' own apps use, so they may change without notice. The request and response shapes were cross-checked against [QuotaBar](https://github.com/QuotaBar/QuotaBar) (MIT); see [third-party notices](THIRD_PARTY_NOTICES.md).
- Read [SECURITY.md](SECURITY.md) for exactly what BurnRate reads, sends and stores.

### Lifecycle tracking

Claude transcript file changes alone do not prove that a turn is running, so they appear as recent activity and do not increase **Tasks running**. The running count uses lifecycle hooks; a live hook state expires to recent activity if no newer event arrives within 90 seconds. The app installs small lifecycle hooks into each agent every time it starts:

- Claude Code: `~/.claude/settings.json`
- Codex: `~/.codex/hooks.json`. Run `/hooks` in Codex once and trust the BurnRate entries.
- Grok CLI: a marked block in `~/.grok/config.toml`

The hooks run a copy of the BurnRate binary that appends one line per event to `~/Library/Application Support/BurnRate/events.jsonl`. Each line holds only the provider, session id, workspace folder name, event name, tool name and timestamp. Prompts and tool input or output are skipped while parsing and never written. Restart running agent sessions after the first launch. To install the hooks without the app, run `burnrate connect`.

## Deck driver

```bash
./burnrate validate -c configs/example.toml        # check a config (no device needed)
./burnrate list                                    # list connected S15s
./burnrate apply -c configs/example.toml           # push images and brightness
./burnrate run -c deck.toml --sync-on-start --allow-shell   # key presses → actions
```

| Command | Purpose |
|---------|---------|
| `board` | Open the live AI board (default with no command) |
| `list` | List connected devices |
| `info` | Device and firmware info |
| `validate -c file` | Check a TOML deck file |
| `apply -c file` | Push images and brightness |
| `set-key --id N --image path` | Update one key |
| `set-strip --id N --image path` | Update one right-panel zone (1–3) |
| `set-side --image path` | Fill the right mini display (split into 3 zones) |
| `clear [--id N]` | Clear one or all keys |
| `brightness N` | Set brightness 0–100 |
| `listen` | Print key events only |
| `run -c file` | Daemon: run actions on key presses |
| `calibrate` | Show position numbers 1–15 on the keys |
| `connect` | Install the agent lifecycle hooks |

Exit codes: `0` ok, `1` usage or config error, `2` device not found, `3` protocol I/O error.

### Deck file

The default path is `./deck.toml` (`-c` / `--config`). `[buttons]` maps physical slots (`button-1` is top-left) to named sections:

```toml
[buttons]
button-1 = "mute"
button-2 = "obs"

[mute]
label = "Mute"
frames = ["icons/mute.png"]          # one or more frames
type = "hotkey"                      # hotkey | open | url | shell | applescript | alert | none
keys = ["cmd", "shift", "m"]

[obs]
label = "OBS"
frames = ["icons/obs.png"]
type = "open"
path = "/Applications/OBS.app"
```

`configs/` contains ready-made decks (developer, streaming, meetings, homelab and more) and an icon set. `apply` and `run --sync-on-start` push frame 0, or `text` when a key has no frames.

**Alert tiles.** `type = "alert"` runs a shell command on an interval (default 60 s). Its first line of output must be a colour, `255,0,0` or `#ff0000`, which fills the key. A failed command shows **E**. Alerts need `run --allow-shell`.

```toml
[api_health]
label = "API"
type = "alert"
command = "curl -sf http://127.0.0.1:8080/health >/dev/null && echo 0,255,0 || echo 255,0,0"
interval = 60
[api_health.press]                   # optional action when pressed
type = "url"
url = "https://status.example.com"
```

**Side display.** The right mini display is three 80×80 zones, not keys. Use `[side] image = "…"` for one tall image split top to bottom, or `[[strip]]` entries with `id = 1|2|3` for each zone.

Shell and alert actions run only with `--allow-shell`.

## Development

```bash
make test            # go test ./...
make lint            # golangci-lint
make dist VERSION=v1.0.0
```

```text
cmd/burnrate/        entry point (also the hook binary when named burnrate-hook-*)
internal/activity/   agent task state, token usage, provider usage, hooks
internal/dashboard/  live board: Fyne window, menu bar, tile choices
internal/image/      tile rendering and JPEG encoding for the panel
internal/protocol/   Mirabox CRT packets
internal/layout/     S15 key map, calibrated against a physical panel
internal/device/     HID open and enumerate (hidapi via cgo)
internal/config/     TOML deck load and validation
internal/actions/    host-side actions
internal/runtime/    key event loop
internal/cli/        Cobra commands
```

Hardware notes:

- **Orientation.** Live-board tiles are rotated 90° counter-clockwise before upload, so text reads upright in the S15's desk orientation. Each tile keeps 4 px of black along its viewed bottom edge so labels stay visible.
- **Protocol.** [docs/protocol.md](docs/protocol.md) has the wire protocol and key map, and [docs/reverse-engineering.md](docs/reverse-engineering.md) has the capture workflow. [docs/PLAN.md](docs/PLAN.md) is the original design plan.

Contributions are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Bundled third-party material is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
