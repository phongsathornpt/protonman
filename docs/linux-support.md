# Linux support

Protonman supports Linux as a first-class CLI target. The TUI uses terminal detection from `golang.org/x/term`, while process lifecycle and Linux-specific syscalls use Go plus `golang.org/x/sys/unix`.

## Current sandbox backend

Linux now uses a native Landlock backend for the `workspace` profile when the kernel exposes Landlock. The policy keeps the host filesystem readable, grants writes only inside the workspace, and preserves the standard writable character devices required by shells. For `read-only` and `strict`, Protonman combines Landlock with a native user namespace and `CLONE_NEWNET` network namespace when user namespaces are available. `bwrap` remains a fallback for hosts that cannot satisfy the native prerequisites. `--sandbox off` requires neither backend.

## Native Go migration

Protonman probes the Linux Landlock ABI and user-namespace configuration directly with Go and `golang.org/x/sys/unix`. The native child bootstrap applies Landlock before executing the shell, so the parent Protonman/TUI process remains unrestricted. Sandbox errors include detected capabilities when a required backend is unavailable.

The filesystem and network sandbox paths are now native Go/Linux implementations. Linux TUI E2E also uses a real `/dev/ptmx` PTY via `golang.org/x/sys/unix`; Linux TUI E2E no longer relies on `PROTONMAN_FORCE_TTY` (or legacy `PROTON_FORCE_TTY`) to pretend a pipe is a terminal. The remaining portability work is compatibility coverage for restricted kernels and older Linux hosts. Bubble Tea remains the TUI framework; no TUI rewrite is required.

## Compatibility testing

The published Linux release target is currently amd64. Linux CI should exercise normal Ubuntu, restricted user-namespace environments, real PTY behavior, and a no-`bwrap` path for the native backend. Linux arm64 is future compatibility coverage rather than a currently published release target.

## Desktop app on GNOME

The Linux desktop app is a CGO/GLIBC Gio binary built for amd64. It supports
GNOME on both Wayland and X11 sessions and requires the standard EGL/OpenGL,
X11/XKB, and Wayland client libraries at runtime. See
[`install.md`](install.md) for the Debian/Ubuntu runtime package list.

Linux desktop builds pass the Gio app ID `dev.protonman.desktop` at link time
(`-X gioui.org/app.ID=dev.protonman.desktop`) so the Wayland app_id and X11
WM_CLASS match the installed `dev.protonman.desktop` launcher. Release packages
include `dev.protonman.desktop` and its scalable SVG icon. `install.sh
--desktop` installs them into `$XDG_DATA_HOME/applications` and
`$XDG_DATA_HOME/icons/hicolor/scalable/apps` and refreshes the desktop/icon
caches when the corresponding tools are available.

System appearance follows GNOME's `org.gnome.desktop.interface color-scheme`
setting through `gsettings`; explicit Catppuccin themes remain available in
the app settings. For a local developer install from source, use
`make install-desktop` (it installs the same launcher, runtime, entry, and icon
on Linux).
