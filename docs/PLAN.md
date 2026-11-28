# Plan: Go CLI for STREONOR S15 (`S15_2428`)

> **Historical document.** This is the original design plan, kept for context. The [README](../README.md) describes how BurnRate works now, and [protocol.md](protocol.md) is the current protocol reference.

Greenfield design for a macOS command-line tool to configure STREONOR Stream Controller S15 keys via USB HID, driven by a TOML config file.

Official STREONOR software is closed (Win/macOS only). There is **no public API** for this brand; the workable path is reverse-engineering the USB HID protocol (very likely the same Mirabox / AJAZZ “Stream Dock” family as the 5×3 / 15-key 293-class devices).

---

## 0. Reality check (do this before coding features)

### What “update the keys” usually means

| Concern | Where it lives | Notes |
|--------|----------------|--------|
| **LCD icon / label image** | Device flash / RAM via HID | Protocol is reverse-engineered for Mirabox 293-class (`CRT` commands) |
| **Actions** (hotkey, open app, script, URL) | Almost always **host-side** | Official app listens for key events and runs actions; device rarely stores full macOS automation |
| **Brightness / clear / boot logo** | Device via HID | Same protocol family |

This tool splits into:

1. **Device layer** — talk HID, push images, brightness, clear.
2. **Host runtime** — map key presses → actions from TOML (daemon mode).
3. **CLI** — apply config, list device, set single key, run daemon.

If STREONOR stores macros on-device, that is a later protocol-discovery item; plan for host-side first (higher success rate).

### Hardware hypothesis

- **S15** = 15 LCD keys → layout **5×3** (row-major or device-specific remap).
- **S15_2428** = product/SKU; confirm with `system_profiler SPUSBDataType` or `ioreg`.
- Protocol family candidates:
  - Mirabox StreamDock CRT protocol (`43 52 54 …` + `LIG` / `CLE` / `DIS` / `STP` / `BAT` / `LOG`) — public reverse engineering exists (e.g. mirabox-streamdock-node).
  - Variant packet sizes (512 vs 1024) and key-ID remaps differ by firmware.

**Gate:** until VID/PID + a few successful image/key packets are captured, treat protocol as **unknown**.

---

## 1. Goals & non-goals

### Goals (v1)

- macOS CLI written in **Go**.
- Detect STREONOR S15 (`S15_2428`) by USB VID/PID (and optional serial).
- **TOML config** describing all 15 buttons (image + action).
- Commands:
  - `list` — show connected devices
  - `apply` — push images (+ optional brightness) from TOML
  - `set-key` — update one key
  - `clear` / `brightness`
  - `run` / `daemon` — listen for presses and execute actions
  - `validate` — schema-check TOML without device
- Single static binary (`go build`), Homebrew-friendly later.

### Non-goals (v1)

- Full clone of official STREONOR UI / Action Flow graph editor.
- Windows/Linux support (design portable HID, but test Mac first).
- Stream Deck / Companion plugin compatibility.
- On-device multi-page profiles until protocol proves it.

---

## 2. Project layout

```text
.
├── cmd/burnrate/
│   └── main.go                 # entrypoint
├── internal/
│   ├── config/                 # TOML load + validate
│   ├── device/                 # HID open, find by VID/PID
│   ├── protocol/               # CRT (or captured) packet builders
│   ├── image/                  # resize, rotate, JPEG encode
│   ├── actions/                # hotkey, open, shell, url, applescript
│   ├── runtime/                # key event loop + dispatch
│   └── layout/                 # S15 5×3 key map + ID remap
├── configs/
│   └── example.toml
├── docs/
│   ├── PLAN.md                 # this file
│   ├── protocol.md             # captured packets, VID/PID (fill in Phase 1)
│   └── reverse-engineering.md  # RE notes
├── go.mod
└── README.md
```

Libraries (planned):

| Area | Package |
|------|---------|
| CLI | `github.com/spf13/cobra` |
| TOML | `github.com/pelletier/go-toml/v2` |
| HID | `github.com/sstallion/go-hid` (or `karalabe/hid`) |
| Images | std `image` + `github.com/disintegration/imaging` or pure Go JPEG |
| Hotkeys (inject) | macOS: `CGEvent` via cgo, or shell out to `osascript` carefully |
| Logging | `log/slog` |

---

## 3. Phase plan

### Phase 1 — Protocol discovery (blocking)

1. Plug in S15; record:
   ```bash
   system_profiler SPUSBDataType
   # or
   ioreg -p IOUSB -l -w 0 | rg -i 'burnrate|vendor|product|idVendor|idProduct'
   ```
2. Install official STREONOR mac app; with device connected, capture USB:
   - **Wireshark** + macOS USB capture, or
   - Log HID reports if the device is pure HID.
3. Capture workflows:
   - App opens / claims device
   - Set brightness
   - Clear one key / all keys
   - Set one key image
   - Press each physical key (map report bytes → key index 1–15)
4. Document in `docs/protocol.md`:
   - VID, PID, usage page
   - Report/packet size
   - Command opcodes
   - Key index mapping (physical grid ↔ firmware ID)
   - Image size, format (JPEG 100×100? rotation?), chunking

**Success criteria:** from a tiny probe you can set one key image and read one key press.

**Fallback:** if packets match Mirabox CRT, port that protocol first and only patch remap/size differences.

### Phase 2 — Core device library (Go)

```text
internal/device
  Find(vid, pid) ([]Device, error)
  Open() error
  Close() error
  Write / Read

internal/protocol
  WakeScreen()
  ClearAll() / ClearKey(id)
  SetBrightness(0–100)
  SetKeyImage(id, jpeg []byte)
  SetBootImage(...)   // optional v1.1
  ReadEvent() (KeyEvent, error)

internal/layout
  // S15: columns=5, rows=3
  PhysicalToDevice(row, col int) int
  DeviceToPhysical(id int) (row, col int)
```

Details to nail:

- Exclusive open (official app must be **quit**).
- Mutex around write/read (Mirabox-style chunked image transfer).
- Timeouts and reconnect.
- macOS permission notes (document; avoid requiring root long-term).

### Phase 3 — TOML config schema

See `configs/example.toml`. Validation rules:

- Unique `id` in 1..15 (or valid row/col).
- Known `action.type`.
- Image path exists on `apply` (warn-only on `validate` if missing).
- Shell actions: never auto-run untrusted paths without flag `--allow-shell`.

### Phase 4 — Image pipeline

1. Load PNG/JPEG (start with these).
2. Resize to device native key resolution (discover; expect ~85–100 px square).
3. Apply rotation/flip if device orientation requires it (common: 180° on Mirabox).
4. Encode JPEG quality ~90–100 (or raw if capture shows otherwise).
5. Optional: generate icon from `text` + colors if no `image`.
6. Chunk upload per protocol.

### Phase 5 — Action runtime (macOS)

| Type | Implementation sketch |
|------|------------------------|
| `hotkey` | CGEventPost via small cgo helper, or `osascript` keystroke |
| `open` | `open` / LaunchServices |
| `url` | `open URL` |
| `shell` | `exec.Command` with timeout, logged stdout/stderr |
| `applescript` | `osascript` |
| `none` | ignore |

`run` loop:

```text
open device → apply images if --sync-on-start
loop:
  ev := ReadEvent()
  if press (and optionally ignore release):
    lookup action by key id
    dispatch async with panic isolation
```

Polish (v1.1+): debounce, `--dry-run`, fsnotify reload, LaunchAgent example.

### Phase 6 — CLI surface

```text
burnrate list
burnrate validate -c deck.toml
burnrate apply -c deck.toml
burnrate set-key --id 3 --image x.png
burnrate clear [--id N]
burnrate brightness 50
burnrate run -c deck.toml [--sync-on-start]
burnrate info
```

Exit codes: 0 ok, 1 usage/config, 2 device missing, 3 protocol I/O.

### Phase 7 — Testing strategy

| Layer | How |
|-------|-----|
| Config | table-driven parse/validate |
| Protocol | golden packet vectors from captures |
| Image | size/format asserts |
| Device | integration build tag `//go:build device` |
| Actions | dry-run + fake executor interface |

CI: unit tests only (no device). Local: manual checklist against hardware.

### Phase 8 — Packaging & docs

- `go install` / release binaries (darwin arm64 + amd64).
- README: quit official app, USB direct, permissions, example TOML.
- `docs/protocol.md` with VID/PID and packet layout.
- Optional: LaunchAgent template, icon pack conventions.

---

## 4. Architecture

```text
┌─────────────┐     apply/set      ┌──────────────┐     HID reports    ┌────────────┐
│  TOML file  │ ───────────────► │ protocol +   │ ─────────────────► │ S15 device │
└─────────────┘                  │ image pipe   │                    └─────┬──────┘
                                 └──────────────┘                          │
┌─────────────┐     run/daemon   ┌──────────────┐     key events         │
│  actions/*  │ ◄─────────────── │   runtime    │ ◄──────────────────────┘
└─────────────┘                  └──────────────┘
```

---

## 5. Risk register

| Risk | Mitigation |
|------|------------|
| Protocol ≠ Mirabox | Phase 1 capture is mandatory; don’t hardcode CRT until confirmed |
| Official app holds exclusive open | Document “quit STREONOR software”; retry with clear error |
| Actions only on host | Ship daemon; don’t promise on-device macros in v1 |
| Key ID remap wrong | Capture all 15 presses; store map in `layout` |
| macOS HID access | Prefer user-space HID API; document any TCC needs |
| Shell config RCE | Validate + explicit `--allow-shell`; no network-fetched TOML by default |

---

## 6. Milestones

| Milestone | Deliverable |
|-----------|-------------|
| **M0** | VID/PID + first successful image write + key press map |
| **M1** | `device` + `protocol` packages; `list` / `brightness` / `set-key` |
| **M2** | TOML schema + `validate` / `apply` for all 15 keys |
| **M3** | Action runtime + `run` (hotkey/open/url/shell) |
| **M4** | Polish: clear unconfigured, text icons, docs, release binary |
| **M5+** | Multi-page, boot logo, fsnotify reload, status panels if S15 has info bar |

---

## 7. First concrete tasks

1. Capture USB identity of **your** S15_2428 (`system_profiler` output). ✅ `0x1500:0x3005`, serial `…2428`, FW `3.S15.02.010`
2. Scaffold Go module + Cobra CLI stubs. ✅
3. Spike HID open + dump first 512/1024-byte reports while pressing keys. ✅ (in 512 / out 1024, usage `0xFFA0/1`)
4. Compare to Mirabox CRT; either adopt or define new `protocol` package. ✅ CRT adopted
5. Lock TOML schema and implement `apply` end-to-end on one key, then all 15. ✅
6. Add `run` daemon last (device UI first, automation second). ✅

---

## 8. Open design decisions

1. **Primary use:** image push only, full host daemon, or both? (Plan assumes both.)
2. **Config location default:** `./deck.toml` vs `~/.config/burnrate/config.toml`.
3. **Shell actions:** allowed by default or opt-in flag?
4. **Multi-device:** single S15 only for v1?
5. **Official app coexistence:** hard exclusive (recommended) vs attempt shared access (usually fails).

---

## Summary

Implement a **Go HID client** for the S15 after **packet capture**, modeled on Mirabox-class Stream Dock behavior if the captures match. Use **TOML** for per-key image + action, split **device protocol** from **host action runtime**, and ship a small CLI: `list` / `apply` / `run`. Phase 1 (VID/PID + RE) is the critical path; everything else is straightforward Go structure once the wire format is known.
