# Gio fork patches

This directory vendors `gioui.org v0.10.3` (upstream module zip) so the desktop
frontend can receive external OS drag-and-drop events without a second native
window or connection. The upstream license is preserved in `LICENSE`.

Root `go.mod` pins the module with:

```text
replace gioui.org => ./third_party/gioui
```

## Upstream base

- Module: `gioui.org`
- Version: `v0.10.3`
- Copied from the Go module cache without unrelated changes.

## Patched files

Patches are limited to the `app` package's native backends, external-drop
plumbing, and one read-only input helper:

- `app/drop.go`, `app/drop_test.go` — platform-neutral external drop
  policy/event API, bounded payload handling, async read timeout helpers, and
  focused unit tests.
- `app/window.go` — `Window.SetExternalDropPolicy` hook, coalesced drop events
  delivered through `Window.Event`, and `ExternalDropEvent` plumbing.
- `app/os_macos.go`, `app/os_macos.m` — `NSView` drag destination callbacks
  (`draggingEntered:`, `draggingUpdated:`, `draggingExited:`,
  `prepareForDragOperation:`, `performDragOperation:`) mapped to MIME offers
  and bounded payload snapshots.
- `app/os_x11.go` — XDND aware window registration, position/status state
  machine, `XdndSelection` transfer with bounded payload reads/timeouts.
- `app/os_wayland.go` — `wl_data_device` drag enter/motion/leave/drop wiring,
  `wl_data_offer` MIME selection, deferred offer finish/destroy after the
  bounded pipe read, and thread-safe wakeup notification.
- `io/input/router.go` — `Router.TagBounds` / `Source.TagBounds` helpers that
  expose the most recent frame bounds for a tagged input area so the desktop
  frontend can publish an atomic composer hit-test snapshot to native drop
  callbacks.

In-app `io/transfer` drag-and-drop behavior is intentionally unchanged.
Unsupported platforms continue to build through the existing upstream files
and reject external drops by default.
