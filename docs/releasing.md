# Releasing Protonman

Git tags are the source of truth for release versions. Stable releases use
`vMAJOR.MINOR.PATCH`; prereleases may use a suffix such as `v1.2.0-rc.1`.

## Version resolution

A Protonman binary resolves its current version in this order:

1. build-time `-ldflags -X` injection
2. Go module build metadata from `debug.ReadBuildInfo`
3. `dev` when neither source contains a release version

`buildinfo.Version()` removes the leading `v`, so a binary built from tag
`v1.2.3` reports `Protonman 1.2.3` through `protonman --version`.

Local `make build` and `make dev` derive their injected version from:

```sh
git describe --tags --always --dirty --match 'v[0-9]*'
```

Override it explicitly when needed:

```sh
make build VERSION=v1.2.3
./bin/protonman --version
```

## Publishing a GitHub Release

Create and push a version tag only after the release commit is merged to and synchronized with `main`:

```sh
make tag TAG=v1.2.3
make tag-push TAG=v1.2.3
```

`make tag` validates the release-tag format, requires a clean working tree, rejects
duplicate local tags, and creates an annotated `Protonman <tag>` tag. Releases are cut from `main`; feature and maintenance branches must merge through a pull request before tagging. `make tag-push`
only pushes an already-created local tag to `origin`.

`.github/workflows/release.yml` then:

- validates the version tag
- runs `make lint`, `make test`, the offline installer integration tests, and `make test-desktop` plus `make test-architecture-desktop` on macOS
- builds CLI/TUI releases and Wails desktop bundles for Linux amd64 and macOS arm64
- injects the exact Git tag into every binary
- smoke-tests CLI and desktop binaries with `--version` before packaging
- packages `protonman_<version>_<os>_<arch>` CLI/TUI archives and `protonman-desktop_<version>_<os>_<arch>` desktop bundles (Linux bundles include the `dev.protonman.desktop` launcher and SVG icon)
- wraps the macOS desktop bundle as `Protonman.app` inside a compressed DMG with an `Applications` shortcut and applies an ad-hoc code signature to nested binaries and the bundle (not Developer ID signed/notarized)
- generates SHA-256 checksums for every archive
- creates the GitHub Release with generated release notes
- installs the published CLI/TUI release through `install.sh --version` on Linux and macOS and verifies its embedded version
- downloads and verifies each published desktop bundle, smoke-tests its bundled runtime and launcher on Linux and macOS, installs the Linux desktop through `install.sh --desktop` to verify its GNOME/XDG entry and icon, and mounts the published macOS DMG to verify `Protonman.app` and its bundled runtime

Prerelease tags such as `v1.2.3-rc.1` create a GitHub prerelease. Re-running
the workflow is safe: existing release assets are uploaded with `--clobber`.

Release assets use these names:

```text
protonman_1.2.3_linux_amd64.tar.gz
protonman_1.2.3_darwin_arm64.tar.gz
protonman-desktop_1.2.3_linux_amd64.tar.gz
protonman-desktop_1.2.3_darwin_arm64.tar.gz
protonman-desktop_1.2.3_darwin_arm64.app.tar.gz
protonman-desktop_1.2.3_darwin_arm64.dmg
checksums.txt
checksums.txt.sig
install.sh
```

The CLI/TUI archive contains `protonman`. The desktop tar archive contains
`protonman-desktop` and the bundled `libexec/protonman` runtime;
Linux archives also contain `dev.protonman.desktop` and
`dev.protonman.desktop.svg` for GNOME/XDG integration.
macOS also publishes `protonman-desktop_<version>_darwin_arm64.app.tar.gz`
containing the single signed `Protonman.app` bundle (built with
`COPYFILE_DISABLE=1` so no AppleDouble `._*` files leak in) for in-app OTA
updates without mounting a DMG.

## Desktop OTA Update Signing (Ed25519)

Protonman Desktop verifies in-app updates fail-closed against a pinned Ed25519
keyring and detached `checksums.txt.sig`. When no public key is embedded,
in-app update installation stays disabled rather than falling back to unsigned
digests.

1. Generate an offline keypair:

   ```sh
   go run scripts/release-sign/main.go keygen --key-id 2026-main
   ```

2. Store `PROTONMAN_UPDATE_SIGNING_KEY` as a GitHub Actions **secret**.
3. Store `PROTONMAN_UPDATE_PUBLIC_KEYS` (and optionally `PROTONMAN_UPDATE_KEY_ID`)
   as GitHub Actions repository **variables** so `build-desktop` embeds the
   public keyring via `-ldflags -X` and `release` / `install-smoke-desktop`
   verify `checksums.txt.sig` fail-closed (missing secret or variable fails the
   release workflow).

To rotate keys, append the new public key to `PROTONMAN_UPDATE_PUBLIC_KEYS`
(keeping the old key during the transition release), update
`PROTONMAN_UPDATE_KEY_ID` and `PROTONMAN_UPDATE_SIGNING_KEY`, and remove the
retired public key in a later release.

Ed25519 OTA signing is independent from Apple Developer ID signing and
notarization, which govern first-launch Gatekeeper approval for downloaded DMGs.
The desktop executable uses `PROTONMAN_BINARY` when set and otherwise resolves
the sibling `libexec/protonman` runtime automatically, so Desktop and its ACP
server always come from the same release tag.

The macOS DMG contains `Protonman.app` (with the desktop executable at
`Contents/MacOS/protonman-desktop` and the bundled runtime at
`Contents/MacOS/libexec/protonman`) plus an `Applications` symlink. The build
script ad-hoc signs the nested binaries and bundle, and verifies the signature,
DMG checksum, mount, app shortcut, and both embedded versions before the asset
is uploaded. Ad-hoc signing protects bundle integrity but does not provide
Developer ID trust or notarization; users may need to approve the first launch
in System Settings → Privacy & Security.

GitHub's latest-release API is intentionally not used to determine the current
binary version. It may be used separately for update checks, because the latest
published release and the binary currently running are different facts.

A versioned Go install also works without explicit linker flags because the existing
`debug.ReadBuildInfo` fallback reads the module version:

```sh
go install github.com/phongsathornpt/protonman/cmd/protonman@v1.2.3
protonman --version
```
