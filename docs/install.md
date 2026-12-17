# Installing Protonman

Protonman release binaries are distributed through GitHub Releases. The currently published and supported release targets are Linux amd64 and macOS arm64. This includes the terminal CLI/TUI (`protonman`) and the native Gio desktop app (`protonman-desktop`).

## Public release install

For the latest stable public release:

```sh
curl -fsSL https://github.com/phongsathornpt/protonman/releases/latest/download/install.sh | sh
```

The installer places `protonman` in `~/.local/bin` by default and verifies the release SHA-256 checksum before executing or installing the downloaded binary.

Verify the install:

```sh
protonman --version
```

If `~/.local/bin` is not on `PATH`, add it through your shell configuration.

## Desktop app install

### macOS DMG (recommended drag-to-Applications install)

Download the latest `protonman-desktop_<version>_darwin_arm64.dmg` from [GitHub Releases](https://github.com/phongsathornpt/protonman/releases), open it, and drag **Protonman** onto the **Applications** shortcut. Then launch it from Applications or Spotlight.

Verify the installed app version:

```sh
/Applications/Protonman.app/Contents/MacOS/protonman-desktop-gio --version
```

The DMG contains `Protonman.app` with the Gio desktop executable and its bundled `libexec/protonman` ACP runtime inside the app bundle. The DMG is compressed and verified during release packaging.

> macOS desktop builds are **ad-hoc signed** (`codesign --sign -`) for bundle integrity, but are not Developer ID signed or notarized. Gatekeeper may still warn about or block the first launch; approve it from **System Settings → Privacy & Security**, or remove quarantine with:
>
> ```sh
> xattr -dr com.apple.quarantine /Applications/Protonman.app
> ```

### Linux GNOME / XDG desktop install

On Linux, `install.sh --desktop` also registers the app with the GNOME app grid and XDG desktop environment:

```sh
curl -fsSL https://github.com/phongsathornpt/protonman/releases/latest/download/install.sh \
  | sh -s -- --desktop
```

It installs:

- `~/.local/bin/protonman-desktop` — launcher
- `~/.local/bin/protonman-desktop-gio` — Gio desktop binary
- `~/.local/bin/libexec/protonman` — bundled CLI/ACP runtime
- `~/.local/share/applications/dev.protonman.desktop` — GNOME/XDG application entry
- `~/.local/share/icons/hicolor/scalable/apps/dev.protonman.desktop.svg` — application icon

`XDG_DATA_HOME` overrides the `~/.local/share` data root. The desktop binary is built with Gio app ID `dev.protonman.desktop`, so the Wayland app_id / X11 WM_CLASS and `StartupWMClass` match the installed `.desktop` entry for correct GNOME grouping and icon display. GNOME light/dark appearance is detected through `org.gnome.desktop.interface color-scheme` (via `gsettings`).

On Debian/Ubuntu GNOME, the runtime libraries are typically installed with:

```sh
sudo apt install libegl1 libgl1 libxkbcommon0 libxkbcommon-x11-0 \
  libwayland-client0 libwayland-cursor0 libwayland-egl1 \
  libx11-6 libx11-xcb1 libxcursor1 libxfixes3 libxrandr2 libxinerama1 libxi6 libxxf86vm1
```

### Scripted desktop install

Install the native desktop app with the same release installer on Linux or macOS:

```sh
curl -fsSL https://github.com/phongsathornpt/protonman/releases/latest/download/install.sh \
  | sh -s -- --desktop
```

The desktop install places `protonman-desktop` (launcher), `protonman-desktop-gio`, and the bundled `libexec/protonman` runtime in `~/.local/bin`. The launcher defaults to that bundled runtime and respects an explicit `PROTONMAN_BINARY` override.

Verify the desktop install:

```sh
protonman-desktop --version
```

Start the app from the command line with `protonman-desktop`. Linux desktop builds require a graphical session with X11 or Wayland, EGL/OpenGL, and the usual X11/XKB/Wayland client libraries; macOS arm64 builds use the system AppKit/Metal frameworks. Use `--bin-dir` with `--desktop` to choose another install directory.

## Install an exact version

```sh
curl -fsSL https://github.com/phongsathornpt/protonman/releases/latest/download/install.sh \
  | sh -s -- --version v1.2.3
```

## Custom install directory

```sh
curl -fsSL https://github.com/phongsathornpt/protonman/releases/latest/download/install.sh \
  | sh -s -- --bin-dir "$HOME/bin"
```

The equivalent environment variables are:

```text
PROTONMAN_VERSION
PROTONMAN_INSTALL_DIR
```

Add `--desktop` to install the desktop app instead of the CLI/TUI binary. The installer never invokes `sudo` automatically. Choose a writable `--bin-dir` if the default is unsuitable.

## Private repository access

When Protonman is private, obtain `install.sh` from an authenticated checkout. Set `GITHUB_TOKEN` or `GH_TOKEN` before running it so the installer can resolve and download private release assets through the GitHub Releases API.

```sh
export GITHUB_TOKEN='<token with repository contents read access>'
./install.sh --version v1.2.3
```

The token is sent only to GitHub API/download requests. It is not written to Protonman configuration or release artifacts.

## Upgrading

Run the installer again. A verified binary is staged in the destination directory and then moved over the existing executable.

```sh
./install.sh
./install.sh --desktop
```

Pin a release when reproducibility matters:

```sh
./install.sh --version v1.3.0
```

## Uninstalling

Remove only the executable:

```sh
rm "$HOME/.local/bin/protonman"
```

For the desktop app, remove its launcher, binary, and bundled runtime:

```sh
rm "$HOME/.local/bin/protonman-desktop" \
  "$HOME/.local/bin/protonman-desktop-gio" \
  "$HOME/.local/bin/libexec/protonman"
```

On Linux, also remove the GNOME/XDG desktop entry and icon:

```sh
rm "$HOME/.local/share/applications/dev.protonman.desktop" \
  "$HOME/.local/share/icons/hicolor/scalable/apps/dev.protonman.desktop.svg"
```

If you installed `Protonman.app` from the macOS DMG, drag it from Applications to the Trash.

Runtime data is intentionally separate and is not deleted by uninstalling the binary. Protonman runtime state lives under `~/.protonman/`.

Delete runtime data only when you explicitly want to remove configuration, sessions, checkpoints, skills, and logs:

```sh
rm -rf "$HOME/.protonman"
```

## Supported release targets

| OS | Architecture | CLI/TUI archive | Desktop bundle |
| :--- | :--- | :--- | :--- |
| Linux | amd64 | `protonman_<version>_linux_amd64.tar.gz` | `protonman-desktop_<version>_linux_amd64.tar.gz` |
| macOS | arm64 | `protonman_<version>_darwin_arm64.tar.gz` | `protonman-desktop_<version>_darwin_arm64.tar.gz` (script) / `.dmg` (drag-to-Applications) |

CLI/TUI and desktop archives are published together with a shared `checksums.txt`. The macOS DMG is the recommended install for the desktop app; the desktop `.tar.gz` remains available for scripted installation via `install.sh --desktop`. Other OS/architecture combinations are not published or supported by the release installer.

## Verification and failure behavior

The installer fails closed when the platform is unsupported, the requested tag is invalid, an asset is missing, no SHA-256 tool is available, the checksum differs, the archive layout is unexpected, or the embedded CLI or desktop version does not match the requested release. Desktop installs verify both `protonman-desktop-gio --version` and the bundled `libexec/protonman --version` before moving files into place.

It supports `sha256sum`, `shasum -a 256`, or `openssl dgst -sha256`. A downloaded binary is not executed until its archive checksum has passed verification.

## Go install

A versioned Go install is also supported:

```sh
go install github.com/phongsathornpt/protonman/cmd/protonman@v1.2.3
```

Go build metadata provides the version fallback for this installation path.
