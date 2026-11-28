# Reverse-engineering notes

## Goal

Determine how the STREONOR S15 (`S15_2428`) talks over USB so `burnrate` can set key images and receive key presses without the official app.

## Status

**Phase 1 complete for v1.**

| Item | Result |
|------|--------|
| USB identity | `0x1500:0x3005`, product `HOTSPOTEKUSB HID DEMO`, serial `…2428` |
| HID | Vendor page `0xFFA0` / usage `1`; in 512 / out 1024 |
| Protocol family | Mirabox CRT (`DIS` / `LIG` / `CLE` / `BAT` / `STP`) |
| Key remap | S15 column-major, right-to-left image ids, calibrated with numbered tiles (see `docs/protocol.md`) |

## Prerequisites

- STREONOR S15 connected via data-capable USB cable (prefer direct port, not a passive hub).
- Official STREONOR software installed (for reference captures only).
- Quit the official app when testing our tool (exclusive open is typical).

## Suggested workflow

1. **Identity** — run `system_profiler SPUSBDataType` / `ioreg` and paste into `protocol.md`.
2. **Baseline** — open Wireshark (USB capture on macOS) or use a HID dump tool; note when the official app claims the interface.
3. **Minimal actions** — one at a time in the official UI:
   - change brightness
   - clear a key
   - set a solid-color or known image on key 1
   - press key 1, then key 15
4. **Diff** — extract OUT reports (host→device) and IN reports (device→host); strip padding zeros; look for ASCII-ish opcodes (`CRT`, `LIG`, `BAT`, etc.).
5. **Replay** — implement the smallest write in Go (`internal/protocol`) and verify on hardware.
6. **Map keys** — press every key; fill the physical→device table in `protocol.md` and `internal/layout`.

## Related public work (not STREONOR-official)

These matched the S15 OEM family (Hotspot / Soomfon / Mirabox):

- [rigor789/mirabox-streamdock-node](https://github.com/rigor789/mirabox-streamdock-node) — CRT protocol demo
- [4ndv/mirajazz](https://github.com/4ndv/mirajazz) — shared CRT write path (packet sizes, BAT/STP)
- [4ndv/opendeck-akp03](https://github.com/4ndv/opendeck-akp03) — Soomfon SE is `0x1500:0x3001` (sibling of S15 `0x3005`)
- Bitfocus Companion Mirabox Stream Dock surface module

Always validate against **your** unit; firmware may tweak key maps or image rotation.

## Safety

- Prefer feature/output reports documented by capture; avoid random bulk writes that could brick firmware (unlikely but possible on some docks).
- Keep official firmware update path available.
- Do not ship shell actions that run remote/untrusted TOML without `--allow-shell`.
