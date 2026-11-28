# Protocol notes — STREONOR S15 (`S15_2428`)

## Device identity

| Field | Value | Source |
|-------|-------|--------|
| Model | S15 / S15_2428 | Product labeling |
| Layout | 15 LCD keys (5×3) + right mini display (3 strip zones) | Product / HSV-293S family |
| USB product string | `HOTSPOTEKUSB HID DEMO` | `ioreg` (Hotspot OEM) |
| Manufacturer | `HOTSPOTEKUSB` | `ioreg` |
| VID | `0x1500` (5376) | `ioreg` / `IOHIDDevice` |
| PID | `0x3005` (12293) | same |
| Serial (example unit) | `XXXXXXXX2428` (suffix `2428` = SKU) | same |
| HID usage page / usage | `0xFFA0` / `0x0001` (vendor) | HID descriptor |
| Also exposes | Keyboard interface (usage page 0x01 / usage 0x06) | composite device |
| Input report size | 512 | HID descriptor |
| Output report size | 1024 | HID descriptor |

### Capture commands (macOS)

```bash
system_profiler SPUSBDataType
ioreg -p IOUSB -l -w 0 | grep -i -E 'hotspot|idVendor|idProduct|USB Product'
# HID:
ioreg -r -c IOHIDDevice -l | grep -A2 -i HOTSPOT
```

## Key index map

Physical grid is **left-to-right, top-to-bottom**, id 1 = top-left.

On this S15, firmware image ids run column-by-column from right to left, with
each column ordered top-to-bottom. The table below was confirmed by uploading
numbered logical positions and reading their locations on the physical panel.

| Physical id | Row | Col | Device report key |
|-------------|-----|-----|-------------------|
| 1 | 0 | 0 | 13 |
| 2 | 0 | 1 | 10 |
| 3 | 0 | 2 | 7 |
| 4 | 0 | 3 | 4 |
| 5 | 0 | 4 | 1 |
| 6 | 1 | 0 | 14 |
| 7 | 1 | 1 | 11 |
| 8 | 1 | 2 | 8 |
| 9 | 1 | 3 | 5 |
| 10 | 1 | 4 | 2 |
| 11 | 2 | 0 | 15 |
| 12 | 2 | 1 | 12 |
| 13 | 2 | 2 | 9 |
| 14 | 2 | 3 | 6 |
| 15 | 2 | 4 | 3 |

Stored in `internal/layout` (`deviceKeyMap`). Adjust with `SetDeviceKeyMap` if a firmware differs.

## Side mini display (strip)

Not a 16th key. On 293S-class units the right panel is three stacked LCD tiles
(same `BAT` upload path as keys). Companion HSV-293S mapping:

| Strip zone (config id) | Position | Device BAT key | Resolution |
|------------------------|----------|----------------|------------|
| 1 | top | 16 (`0x10`) | 80×80 |
| 2 | middle | 17 (`0x11`) | 80×80 |
| 3 | bottom | 18 (`0x12`) | 80×80 |

Config: `[[strip]]` per zone, or `[side] image = "…"` to split one tall image into all three.
CLI: `set-strip --id N --image path`, `set-side --image path`.

Some firmwares also expose a full-panel **boot logo** via `CRT LOG` (800×480 / 854×480);
that path is not implemented yet — strip zones cover live “place an image on the side” use.

## Commands (host → device)

Mirabox **CRT** framing. Each command is:

1. HID report ID `0x00` (device has no report IDs)
2. Payload of **1024** bytes: `43 52 54 00 00` (`CRT\0\0`) + opcode body + zero pad

| Host → device | Body after `CRT\0\0` | Notes |
|---------------|----------------------|-------|
| Wake / display on | `44 49 53 00 00` (`DIS`) | |
| Brightness | `4C 49 47 00 00 XX` (`LIG`) | `XX` = 0–100 |
| Clear key / all | `43 4C 45 00 00 00 KK` (`CLE`) | `KK` = device key or `0xFF` all |
| Set key image (header) | `42 41 54 00 00 HH LL KK` (`BAT`) | BE16 size, device key |
| Image payload chunks | raw JPEG bytes in 1024-byte reports (report ID + pad) | no CRT prefix on data |
| Refresh | `53 54 50 00 00` (`STP`) | flush after image(s) |
| Keep-alive | `43 4F 4E 4E 45 43 54` (`CONNECT`) | optional |
| Sleep | `48 41 4E` (`HAN`) | optional |

### BAT example (from Mirabox-family captures)

```text
43 52 54 00 00 42 41 54 00 00 08 7C 0D   # size 0x087C, device key 0x0D
… JPEG chunks …
43 52 54 00 00 53 54 50 00 00 …          # STP
```

## Key events (device → host)

Input report size **512**.

| Field | Offset | Notes |
|-------|--------|-------|
| Prefix | 0–2 | `41 43 4B` (`ACK`) |
| Key id | 9 | **device** key (remap via layout) |
| State | 10 | non-zero = pressed; some firmwares press-only |

Some stacks may prepend a `0x00` report ID; the parser accepts either.

## Image format

| Property | Keys | Side strip zones |
|----------|------|------------------|
| Width × height | 100×100 | 80×80 each |
| Encoding | JPEG quality ~95 | same |
| Rotation / flip | 180° before encode | same default |
| Upload | `BAT` + device key 1–15 (remapped) | `BAT` + device key 16–18 |

## Family notes

STREONOR S15 shares the Hotspot / Soomfon / Mirabox Stream Dock OEM line:

- Same VID family as Soomfon Stream Controller SE (`0x1500:0x3001`)
- Wire format matches public CRT reverse engineering (e.g. mirabox-streamdock-node, mirajazz)
- Packet size 1024 on output matches protocol v2+ class devices

## Capture checklist

- [x] VID/PID/serial recorded
- [x] HID usage page / report sizes
- [x] CRT command layout (from family RE + descriptor)
- [x] 293-class key remap applied
- [ ] All 15 physical keys pressed on **this** unit to reconfirm map
- [ ] Brightness / clear / single-key image verified on hardware
- [ ] Firmware version string (feature report may be unavailable)

## References

- [rigor789/mirabox-streamdock-node](https://github.com/rigor789/mirabox-streamdock-node)
- [4ndv/mirajazz](https://github.com/4ndv/mirajazz)
- [4ndv/opendeck-akp03](https://github.com/4ndv/opendeck-akp03) (Soomfon `0x1500:0x3001`)
