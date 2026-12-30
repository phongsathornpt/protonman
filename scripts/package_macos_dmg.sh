#!/bin/sh
set -eu

usage() {
	cat <<'USAGE'
Usage: scripts/package_macos_dmg.sh <version> <desktop-binary> <cli-runtime> <output-dmg> [output-app-tarball]

Builds Protonman.app with the bundled CLI/ACP runtime, applies an ad-hoc code
signature to the nested binaries and app bundle, and wraps it in a compressed,
verified macOS disk image (UDZO) containing an Applications link. When the
optional fifth argument is given, also writes a COPYFILE_DISABLE=1 tar.gz
containing the single signed Protonman.app bundle for in-app OTA updates.
Ad-hoc signing does not notarize the app; Gatekeeper may still require
first-launch approval.
USAGE
}

die() {
	printf 'package_macos_dmg: %s\n' "$*" >&2
	exit 1
}

[ "$#" -eq 4 ] || [ "$#" -eq 5 ] || {
	usage >&2
	exit 2
}

version=${1#v}
desktop_binary=$2
cli_runtime=$3
output_dmg=$4
output_app_tarball=${5:-}

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
icon_path=${PROTONMAN_APP_ICON:-"$script_dir/../apps/desktop/packaging/macos/AppIcon.icns"}

printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?$' ||
	die "invalid version: $version"
[ -x "$desktop_binary" ] || die "desktop binary not executable: $desktop_binary"
[ -x "$cli_runtime" ] || die "CLI runtime not executable: $cli_runtime"
[ -f "$icon_path" ] || die "app icon not found: $icon_path"
command -v hdiutil >/dev/null 2>&1 || die "hdiutil is required (run on macOS)"
command -v codesign >/dev/null 2>&1 || die "codesign is required (run on macOS)"

build_number=${BUILD_NUMBER:-}
if [ -z "$build_number" ]; then
	build_number=$(git rev-list --count HEAD 2>/dev/null || printf '1')
fi
case "$build_number" in
*[!0-9]* | '') build_number=1 ;;
esac

work=$(mktemp -d "${TMPDIR:-/tmp}/protonman-dmg.XXXXXX")
mounted=""
cleanup() {
	if [ -n "$mounted" ]; then
		hdiutil detach "$mounted" >/dev/null 2>&1 || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT HUP INT TERM

app="$work/Protonman.app"
mkdir -p "$app/Contents/MacOS/libexec" "$app/Contents/Resources"
install -m 0755 "$desktop_binary" "$app/Contents/MacOS/protonman-desktop"
install -m 0755 "$cli_runtime" "$app/Contents/MacOS/libexec/protonman"
install -m 0644 "$icon_path" "$app/Contents/Resources/AppIcon.icns"
printf 'APPL????' > "$app/Contents/PkgInfo"
ghostty_lib=${PROTONMAN_GHOSTTY_VT_LIB:-}
if [ -n "$ghostty_lib" ]; then
	[ -f "$ghostty_lib" ] || die "libghostty-vt library not found: $ghostty_lib"
	install -m 0644 "$ghostty_lib" "$app/Contents/Resources/libghostty-vt.dylib"
fi

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>Protonman</string>
	<key>CFBundleExecutable</key>
	<string>protonman-desktop</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>CFBundleIdentifier</key>
	<string>dev.protonman.desktop</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>Protonman</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${version}</string>
	<key>CFBundleVersion</key>
	<string>${build_number}</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.developer-tools</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSPrincipalClass</key>
	<string>NSApplication</string>
</dict>
</plist>
PLIST
if command -v plutil >/dev/null 2>&1; then
	plutil -lint "$app/Contents/Info.plist" >/dev/null || die "generated Info.plist is invalid"
fi

# Ad-hoc sign nested executables before sealing the app bundle. This protects
# bundle integrity and keeps Apple Silicon happy, but Gatekeeper still treats
# the app as not Developer ID signed / not notarized.
codesign --force --sign - --timestamp=none "$app/Contents/MacOS/libexec/protonman" >/dev/null ||
	die "ad-hoc codesign failed for bundled Protonman runtime"
if [ -n "$ghostty_lib" ]; then
	codesign --force --sign - --timestamp=none "$app/Contents/Resources/libghostty-vt.dylib" >/dev/null ||
		die "ad-hoc codesign failed for libghostty-vt.dylib"
fi
codesign --force --sign - --timestamp=none "$app/Contents/MacOS/protonman-desktop" >/dev/null ||
	die "ad-hoc codesign failed for desktop binary"
codesign --force --sign - --timestamp=none "$app" >/dev/null ||
	die "ad-hoc codesign failed for Protonman.app"
codesign --verify --deep --strict "$app" >/dev/null 2>&1 ||
	die "ad-hoc signature verification failed for Protonman.app"

# The app executable resolves its ACP runtime as a sibling libexec/protonman,
# keeping the GUI and bundled CLI on the exact same release tag.
dmg_root="$work/dmg-root"
mkdir -p "$dmg_root"
cp -R "$app" "$dmg_root/Protonman.app"
ln -s /Applications "$dmg_root/Applications"

tmp_dmg="$work/output.dmg"
hdiutil create \
	-volname "Protonman" \
	-srcfolder "$dmg_root" \
	-ov \
	-fs HFS+ \
	-format UDZO \
	-imagekey zlib-level=9 \
	"$tmp_dmg" >/dev/null
hdiutil verify "$tmp_dmg" >/dev/null

mount_dir="$work/mount"
mkdir -p "$mount_dir"
hdiutil attach -nobrowse -readonly -mountpoint "$mount_dir" "$tmp_dmg" >/dev/null
mounted="$mount_dir"

[ -d "$mount_dir/Protonman.app" ] || die "DMG missing Protonman.app"
[ -L "$mount_dir/Applications" ] || die "DMG missing Applications shortcut"
[ -f "$mount_dir/Protonman.app/Contents/Resources/AppIcon.icns" ] || die "DMG app missing AppIcon.icns"
if [ -n "$ghostty_lib" ]; then
	[ -f "$mount_dir/Protonman.app/Contents/Resources/libghostty-vt.dylib" ] || die "DMG app missing libghostty-vt.dylib"
fi
codesign --verify --deep --strict "$mount_dir/Protonman.app" >/dev/null 2>&1 ||
	die "DMG app ad-hoc signature failed verification"
signature_info=$(codesign -dv --verbose=4 "$mount_dir/Protonman.app" 2>&1) ||
	die "could not inspect DMG app signature"
printf '%s\n' "$signature_info" | grep -q 'Signature=adhoc' ||
	die "DMG app is not ad-hoc signed"
actual_desktop=$("$mount_dir/Protonman.app/Contents/MacOS/protonman-desktop" --version 2>/dev/null) ||
	die "DMG app binary failed version verification"
[ "$actual_desktop" = "Protonman Desktop $version" ] ||
	die "DMG app version mismatch: got '$actual_desktop', want 'Protonman Desktop $version'"
actual_runtime=$("$mount_dir/Protonman.app/Contents/MacOS/libexec/protonman" --version 2>/dev/null) ||
	die "DMG bundled runtime failed version verification"
[ "$actual_runtime" = "Protonman $version" ] ||
	die "DMG bundled runtime version mismatch: got '$actual_runtime', want 'Protonman $version'"

hdiutil detach "$mount_dir" >/dev/null
mounted=""
mkdir -p "$(dirname -- "$output_dmg")"
mv -f "$tmp_dmg" "$output_dmg"
printf 'Created %s\n' "$output_dmg"

if [ -n "$output_app_tarball" ]; then
	tmp_tar="$work/output.app.tar.gz"
	COPYFILE_DISABLE=1 tar -C "$work" -czf "$tmp_tar" "Protonman.app"
	# Fail if any AppleDouble metadata file leaked into the archive.
	if tar -tzf "$tmp_tar" | grep -qE '(^|/)\._'; then
		die "app tarball contains AppleDouble metadata files"
	fi
	mkdir -p "$(dirname -- "$output_app_tarball")"
	mv -f "$tmp_tar" "$output_app_tarball"
	printf 'Created %s\n' "$output_app_tarball"
fi
