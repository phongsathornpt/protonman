# Gio fork patches

This directory vendors `gioui.org v0.10.3` (upstream module zip) so the desktop
frontend can receive external OS drag-and-drop events without a second native
window or connection. The upstream license is preserved in `LICENSE`.

Root `go.mod` pins the module with:

```text
replace gioui.org => ./pkg/gioui
```

## Upstream base & audit

- Module: `gioui.org`
- Version: `v0.10.3` (originally vendored in commit `525db3ed`, moved from
  `third_party/gioui` to `pkg/gioui`)
- Pre-vendor `go.sum` hashes:
  - Module zip: `h1:ZiJ4CRvmPQEl2Ee0lK6JQ9WepiA628YmbjibiBVnBTw=`
  - `go.mod`: `h1:x8MAOooc/v4UUaB5o6BS/FpYdxnzh3LBvZlTBmYpnlQ=`
- Upstream comparison: `diff -rq "$(go env GOMODCACHE)/gioui.org@v0.10.3" pkg/gioui`
  confirms every file outside the 3 added files and 6 modified files listed
  below is byte-for-byte identical to upstream `gioui.org@v0.10.3` (including
  `go.mod`, `go.sum`, and `LICENSE`).

## License & copyright audit

- Protonman repository root license: `Apache-2.0` (`LICENSE`).
- `pkg/gioui/LICENSE`: dual-licensed **`Unlicense OR MIT`**
  (`Copyright (c) 2019 The Gio authors`).
- SPDX headers: all 212 SPDX-tagged source files (including every added and
  modified file below) carry `SPDX-License-Identifier: Unlicense OR MIT`.
- Generated Wayland protocol bindings retain their upstream permissive
  copyright headers:
  - `app/wayland_xdg_shell.{c,h}` — MIT License (Kristian Høgsberg, Rafael
    Antognolli, Jasper St. Pierre, Intel, Samsung, Red Hat)
  - `app/wayland_xdg_decoration.{c,h}` — MIT License (Simon Ser)
  - `app/wayland_text_input.{c,h}` — permissive X11/HPND notice (Intel, Jan
    Arne Petersen, Red Hat, Purism SPC)
- Compatibility & obligations: `Unlicense`, `MIT`, and the Wayland permissive
  notices are compatible with modifying, bundling, and redistributing inside
  an `Apache-2.0` repository, provided `pkg/gioui/LICENSE` and all upstream
  copyright/permission notices remain intact.

## Patched files

Patches are limited to the `app` package's native backends, external-drop
plumbing, and one read-only input helper:

### Added files

- `PATCHES.md` — this upstream audit, license record, and patch manifest.
- `app/drop.go` (188 lines) — platform-neutral external drop API
  (`ExternalDropKind`, `ExternalDropEvent`, `ExternalDropPolicy`,
  `Window.SetExternalDropPolicy`, `callbacks.ExternalDropMIME`), consecutive
  `ExternalDropOver` coalescing (`queueExternalDrop`), bounded payload limit
  (`MaxExternalDropPayload = 32 << 20`), and async read timeout helper
  (`externalDropReadTimeout = 5 * time.Second`, `readExternalDropPayload`,
  `startExternalDropRead`).
- `app/drop_test.go` (63 lines) — unit tests for payload bounds, read timeout,
  and MIME policy validation.

### Modified files (diff vs upstream `gioui.org@v0.10.3`)

- `app/window.go` (`+12 / -0`) — adds `atomic.Pointer[externalDropPolicyBox]`
  on `Window`, queues `ExternalDropEvent` in `coalesced.drops`, and delivers
  queued drop events from `Window.Event`.
- `io/input/router.go` (`+24 / -0`) — adds `Router.TagBounds` and
  `Source.TagBounds` returning the most recent frame bounds of a tagged input
  area for the desktop frontend's atomic composer/timeline hit-test snapshot.
- `app/os_macos.go` (`+48 / -0`), `app/os_macos.m` (`+167 / -0`) — registers
  `GioView` for `NSPasteboardTypeFileURL`, `NSPasteboardTypePNG`,
  `NSPasteboardTypeTIFF`, `public.jpeg`, and `com.compuserve.gif`; implements
  `draggingEntered:`, `draggingUpdated:`, `draggingExited:`,
  `prepareForDragOperation:`, and `performDragOperation:`; maps pasteboard
  offers to MIME types, converts coordinates to backing-scale window pixels, and
  enforces `gioMaxExternalDropPayload` (32 MiB) via `gio_onExternalDropMIME` /
  `gio_onExternalDropEvent`.
- `app/os_x11.go` (`+480 / -1`) — adds XDND atoms (`XdndAware`, `XdndEnter`,
  `XdndPosition`, `XdndStatus`, `XdndLeave`, `XdndDrop`, `XdndFinished`,
  `XdndSelection`, `XdndActionCopy`, `XdndTypeList`, and transfer property),
  window state machine (`handleXdndEnter/Position/Leave/Drop`), poll timeout
  enforcement (`externalDropReadTimeout`), and bounded `XdndSelection` reads
  via `XGetWindowProperty` (`MaxExternalDropPayload`, rejecting `bytesAfter > 0`
  and non-8-bit property formats).
- `app/os_wayland.go` (`+325 / -22`) — adds `gio_wl_data_offer_finish`
  version-guarded wrapper (for Wayland < 1.20 header compatibility),
  `wl_data_device` drag offer lifecycle tracking (`dragOffer`,
  `pendingDropOffers`, `removeOffer`, `flushOffers`, `clearDrag`,
  `finishDropOffer`), pipe-backed async payload reads (`gio_onDataDeviceDrop`
  calling `wl_data_offer_receive`), and thread-safe completion delivery onto
  the display loop via `dropReads`.

In-app `io/transfer` drag-and-drop behavior is intentionally unchanged.
Unsupported platforms continue to build through the existing upstream files
and reject external drops by default.

## Re-auditing on upstream upgrade

When upgrading `gioui.org`, copy the new upstream module into a clean tree,
reapply only the files listed above, update the version and `go.sum` hashes in
this file, recheck `LICENSE` and SPDX/copyright headers, and rerun:

```sh
diff -rq "$(go env GOMODCACHE)/gioui.org@<version>" pkg/gioui
(cd pkg/gioui && go test ./app -run ExternalDrop)
make test-architecture test-architecture-desktop test-desktop desktop
```
