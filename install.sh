#!/bin/sh
set -eu

REPOSITORY="phongsathornpt/protonman"
GITHUB_URL="https://github.com"
API_URL="https://api.github.com"
BINARY_NAME="protonman"
VERSION="${PROTONMAN_VERSION:-}"
BIN_DIR="${PROTONMAN_INSTALL_DIR:-${HOME:-}/.local/bin}"
TOKEN="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
INSTALL_DESKTOP=0
INSTALL_OS=""
TMP_DIR=""
INSTALL_TMP=""
INSTALL_TMP_CLI=""
INSTALL_TMP_GHOSTTY=""
INSTALL_TMP_ENTRY=""
INSTALL_TMP_ICON=""
RELEASE_JSON=""

usage() {
	cat <<'USAGE'
Install Protonman from GitHub Releases.

Usage:
  install.sh [--version v1.2.3] [--bin-dir PATH] [--desktop]

Options:
  --version VERSION  Install an exact release tag. Defaults to latest stable.
  --bin-dir PATH     Install directory. Defaults to $HOME/.local/bin.
  --desktop          Install the desktop app with its bundled Protonman runtime
                     (also installs the GNOME/XDG application entry and icon on Linux).
  -h, --help         Show this help.

Environment:
  PROTONMAN_VERSION       Default release tag when --version is omitted.
  PROTONMAN_INSTALL_DIR   Default install directory when --bin-dir is omitted.
  GITHUB_TOKEN, GH_TOKEN  Optional token for private GitHub releases.
USAGE
}

die() {
	printf 'protonman installer: %s\n' "$*" >&2
	exit 1
}

cleanup() {
	for tmp in "$INSTALL_TMP" "$INSTALL_TMP_CLI" "$INSTALL_TMP_GHOSTTY" "$INSTALL_TMP_ENTRY" "$INSTALL_TMP_ICON"; do
		if [ -n "$tmp" ]; then
			rm -f "$tmp"
		fi
	done
	if [ -n "$TMP_DIR" ]; then
		rm -rf "$TMP_DIR"
	fi
}

trap cleanup EXIT HUP INT TERM

curl_request() {
	if [ -n "$TOKEN" ]; then
		curl -H "Authorization: Bearer $TOKEN" "$@"
	else
		curl "$@"
	fi
}

require_command() {
	command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"
}

validate_version() {
	printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?$' ||
		die "invalid release version: $1"
}

github_api_json() {
	curl_request -fsSL --retry 3 --connect-timeout 10 \
		-H "Accept: application/vnd.github+json" "$1"
}

resolve_latest_version() {
	if [ -n "$TOKEN" ]; then
		latest_json=$(github_api_json "$API_URL/repos/$REPOSITORY/releases/latest") ||
			die "could not resolve the latest Protonman release"
		latest_version=$(printf '%s' "$latest_json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
	else
		latest_url=$(curl_request -fsSL --retry 3 --connect-timeout 10 \
			-o /dev/null -w '%{url_effective}' "$GITHUB_URL/$REPOSITORY/releases/latest") ||
			die "could not resolve the latest Protonman release"
		latest_version=${latest_url##*/}
	fi
	[ -n "$latest_version" ] || die "latest Protonman release did not contain a version tag"
	validate_version "$latest_version"
	printf '%s\n' "$latest_version"
}

load_release_json() {
	[ -n "$TOKEN" ] || return 0
	if [ -z "$RELEASE_JSON" ]; then
		RELEASE_JSON=$(github_api_json "$API_URL/repos/$REPOSITORY/releases/tags/$VERSION") ||
			die "could not load release metadata for $VERSION"
	fi
}

release_asset_api_url() {
	asset_name=$1
	load_release_json
	asset_url=$(printf '%s\n' "$RELEASE_JSON" | awk -v want="$asset_name" '
		/"url"[[:space:]]*:[[:space:]]*"[^"]*\/releases\/assets\/[0-9][0-9]*"/ {
			url = $0
			sub(/^.*"url"[[:space:]]*:[[:space:]]*"/, "", url)
			sub(/".*$/, "", url)
		}
		/"name"[[:space:]]*:[[:space:]]*"/ {
			name = $0
			sub(/^.*"name"[[:space:]]*:[[:space:]]*"/, "", name)
			sub(/".*$/, "", name)
			if (name == want && url != "") {
				print url
				exit
			}
		}')
	[ -n "$asset_url" ] || die "release asset not found: $asset_name"
	printf '%s\n' "$asset_url"
}

detect_os() {
	case "$(uname -s)" in
	Linux) printf '%s\n' linux ;;
	Darwin) printf '%s\n' darwin ;;
	*) die "unsupported operating system: $(uname -s)" ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) printf '%s\n' amd64 ;;
	arm64 | aarch64) printf '%s\n' arm64 ;;
	*) die "unsupported architecture: $(uname -m)" ;;
	esac
}

download_release_asset() {
	asset_name=$1
	destination=$2
	if [ -n "$TOKEN" ]; then
		asset_url=$(release_asset_api_url "$asset_name")
		curl_request -fsSL --retry 3 --connect-timeout 10 \
			-H "Accept: application/octet-stream" -o "$destination" "$asset_url" ||
			die "download failed: $asset_name"
	else
		url="$GITHUB_URL/$REPOSITORY/releases/download/$VERSION/$asset_name"
		curl_request -fsSL --retry 3 --connect-timeout 10 -o "$destination" "$url" ||
			die "download failed: $url"
	fi
}

sha256_file() {
	file=$1
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$file" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$file" | awk '{print $1}'
	elif command -v openssl >/dev/null 2>&1; then
		openssl dgst -sha256 "$file" | awk '{print $NF}'
	else
		die "no SHA-256 verification tool found (sha256sum, shasum, or openssl required)"
	fi
}

verify_checksum() {
	archive=$1
	checksums=$2
	archive_name=$3
	expected=$(awk -v name="$archive_name" '$2 == name {print $1; exit}' "$checksums")
	[ -n "$expected" ] || die "checksum entry not found for $archive_name"
	actual=$(sha256_file "$archive")
	[ "$actual" = "$expected" ] || die "checksum mismatch for $archive_name"
}

verify_archive_layout() {
	archive=$1
	entries=$(tar -tzf "$archive") || die "could not inspect release archive"
	[ "$entries" = "$BINARY_NAME" ] || die "unexpected archive contents: $entries"
}

verify_desktop_archive_layout() {
	archive=$1
	entries=$(tar -tzf "$archive") || die "could not inspect desktop archive"
	has_desktop=0
	has_cli=0
	has_entry=0
	has_icon=0
	while IFS= read -r entry; do
		[ -n "$entry" ] || continue
		case "$entry" in
		protonman-desktop) has_desktop=1 ;;
		libexec/protonman) has_cli=1 ;;
		libexec | libexec/) ;;
		libghostty-vt.so) [ "$INSTALL_OS" = "linux" ] || die "unexpected desktop archive entry: $entry" ;;
		dev.protonman.desktop) has_entry=1 ;;
		dev.protonman.desktop.svg) has_icon=1 ;;
		*) die "unexpected desktop archive entry: $entry" ;;
		esac
	done <<EOF
$entries
EOF
	if [ "$INSTALL_OS" = "linux" ]; then
		[ "$has_desktop$has_cli$has_entry$has_icon" = "1111" ] ||
			die "Linux desktop archive is missing its GNOME/XDG desktop entry or icon"
	else
		[ "$has_desktop$has_cli" = "11" ] || die "desktop archive layout is incomplete"
	fi
}

stage_file() {
	source=$1
	destination=$2
	mode=${3:-0755}
	if command -v install >/dev/null 2>&1; then
		install -m "$mode" "$source" "$destination" || die "could not stage $(basename "$destination")"
	else
		cp "$source" "$destination" || die "could not stage $(basename "$destination")"
		chmod "$mode" "$destination" || die "could not set mode on $(basename "$destination")"
	fi
}

desktop_entry_quote() {
	escaped=$(printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e 's/`/\\`/g' -e 's/\$/\\$/g' -e 's/%/%%/g')
	printf '"%s"' "$escaped"
}

install_binary() {
	source=$1
	destination_dir=$2
	mkdir -p "$destination_dir" || die "could not create install directory: $destination_dir"
	[ -d "$destination_dir" ] || die "install path is not a directory: $destination_dir"
	[ -w "$destination_dir" ] || die "install directory is not writable: $destination_dir (use --bin-dir)"

	INSTALL_TMP="$destination_dir/.${BINARY_NAME}.install.$$"
	stage_file "$source" "$INSTALL_TMP"
	mv -f "$INSTALL_TMP" "$destination_dir/$BINARY_NAME" || die "could not install Protonman"
	INSTALL_TMP=""
	RELEASE_JSON=""
}

install_desktop_bundle() {
	source_dir=$1
	destination_dir=$2
	mkdir -p "$destination_dir/libexec" || die "could not create desktop install directory: $destination_dir"
	[ -d "$destination_dir" ] || die "install path is not a directory: $destination_dir"
	[ -d "$destination_dir/libexec" ] || die "desktop libexec path is not a directory: $destination_dir/libexec"
	[ -w "$destination_dir" ] || die "install directory is not writable: $destination_dir (use --bin-dir)"
	[ -w "$destination_dir/libexec" ] || die "desktop libexec directory is not writable: $destination_dir/libexec"

	INSTALL_TMP="$destination_dir/.protonman-desktop.install.$$"
	INSTALL_TMP_CLI="$destination_dir/libexec/.protonman.install.$$"
	stage_file "$source_dir/protonman-desktop" "$INSTALL_TMP"
	stage_file "$source_dir/libexec/protonman" "$INSTALL_TMP_CLI"

	if [ "$INSTALL_OS" = "linux" ] && [ -f "$source_dir/libghostty-vt.so" ]; then
		INSTALL_TMP_GHOSTTY="$destination_dir/.libghostty-vt.so.install.$$"
		stage_file "$source_dir/libghostty-vt.so" "$INSTALL_TMP_GHOSTTY" 0644
		mv -f "$INSTALL_TMP_GHOSTTY" "$destination_dir/libghostty-vt.so" || die "could not install libghostty-vt.so"
		INSTALL_TMP_GHOSTTY=""
	fi

	mv -f "$INSTALL_TMP" "$destination_dir/protonman-desktop" || die "could not install protonman-desktop"
	INSTALL_TMP=""
	mv -f "$INSTALL_TMP_CLI" "$destination_dir/libexec/protonman" || die "could not install bundled Protonman runtime"
	INSTALL_TMP_CLI=""
	RELEASE_JSON=""
}

install_linux_desktop_integration() {
	source_dir=$1
	bin_dir=$2
	desktop_src="$source_dir/dev.protonman.desktop"
	icon_src="$source_dir/dev.protonman.desktop.svg"
	[ -f "$desktop_src" ] || die "desktop archive is missing dev.protonman.desktop"
	[ -f "$icon_src" ] || die "desktop archive is missing dev.protonman.desktop.svg"

	data_home="${XDG_DATA_HOME:-${HOME:-}/.local/share}"
	[ -n "$data_home" ] || die "desktop data directory is empty; set XDG_DATA_HOME or HOME"
	applications_dir="$data_home/applications"
	icons_dir="$data_home/icons/hicolor/scalable/apps"
	mkdir -p "$applications_dir" "$icons_dir" || die "could not create GNOME/XDG application directories"
	[ -d "$applications_dir" ] || die "applications path is not a directory: $applications_dir"
	[ -d "$icons_dir" ] || die "icon path is not a directory: $icons_dir"
	[ -w "$applications_dir" ] || die "applications directory is not writable: $applications_dir"
	[ -w "$icons_dir" ] || die "icon directory is not writable: $icons_dir"

	exec_value=$(desktop_entry_quote "$bin_dir/protonman-desktop")
	INSTALL_TMP_ENTRY="$applications_dir/.dev.protonman.desktop.install.$$"
	INSTALL_TMP_ICON="$icons_dir/.dev.protonman.desktop.svg.install.$$"

	while IFS= read -r line || [ -n "$line" ]; do
		case "$line" in
		Exec=*) printf 'Exec=%s\n' "$exec_value" ;;
		TryExec=*) ;;
		*) printf '%s\n' "$line" ;;
		esac
	done < "$desktop_src" > "$INSTALL_TMP_ENTRY" || die "could not stage desktop entry"
	chmod 0644 "$INSTALL_TMP_ENTRY" || die "could not set desktop entry permissions"
	stage_file "$icon_src" "$INSTALL_TMP_ICON" 0644

	mv -f "$INSTALL_TMP_ENTRY" "$applications_dir/dev.protonman.desktop" || die "could not install GNOME/XDG desktop entry"
	INSTALL_TMP_ENTRY=""
	mv -f "$INSTALL_TMP_ICON" "$icons_dir/dev.protonman.desktop.svg" || die "could not install desktop icon"
	INSTALL_TMP_ICON=""

	if command -v update-desktop-database >/dev/null 2>&1; then
		update-desktop-database "$applications_dir" >/dev/null 2>&1 || true
	fi
	if command -v gtk-update-icon-cache >/dev/null 2>&1; then
		gtk-update-icon-cache -q -t "$data_home/icons/hicolor" >/dev/null 2>&1 || true
	fi
	printf 'Installed desktop entry %s\n' "$applications_dir/dev.protonman.desktop"
}

install_cli_release() {
	archive_path=$1
	plain_version=$2
	verify_archive_layout "$archive_path"
	tar -xzf "$archive_path" -C "$TMP_DIR" "$BINARY_NAME" || die "could not extract Protonman"

	extracted="$TMP_DIR/$BINARY_NAME"
	[ -f "$extracted" ] || die "release archive did not contain $BINARY_NAME"
	chmod 0755 "$extracted" || die "could not make downloaded binary executable"
	expected_version="Protonman $plain_version"
	actual_version=$("$extracted" --version 2>/dev/null) || die "downloaded binary failed version verification"
	[ "$actual_version" = "$expected_version" ] ||
		die "downloaded binary version mismatch: got '$actual_version', want '$expected_version'"

	install_binary "$extracted" "$BIN_DIR"
	installed_version=$("$BIN_DIR/$BINARY_NAME" --version 2>/dev/null) || die "installed binary failed verification"
	[ "$installed_version" = "$expected_version" ] || die "installed binary version mismatch: $installed_version"

	printf 'Installed %s to %s/%s\n' "$expected_version" "$BIN_DIR" "$BINARY_NAME"
}

install_desktop_release() {
	archive_path=$1
	plain_version=$2
	verify_desktop_archive_layout "$archive_path"
	desktop_dir="$TMP_DIR/desktop"
	mkdir -p "$desktop_dir" || die "could not prepare desktop extraction directory"
	tar -xzf "$archive_path" -C "$desktop_dir" || die "could not extract desktop bundle"

	desktop_binary="$desktop_dir/protonman-desktop"
	bundled_cli="$desktop_dir/libexec/protonman"
	[ -f "$desktop_binary" ] || die "desktop archive did not contain protonman-desktop"
	[ -f "$bundled_cli" ] || die "desktop archive did not contain libexec/protonman"
	chmod 0755 "$desktop_binary" "$bundled_cli" || die "could not make desktop bundle executable"

	expected_desktop="Protonman Desktop $plain_version"
	actual_desktop=$("$desktop_binary" --version 2>/dev/null) || die "downloaded desktop binary failed version verification"
	[ "$actual_desktop" = "$expected_desktop" ] ||
		die "downloaded desktop binary version mismatch: got '$actual_desktop', want '$expected_desktop'"
	expected_cli="Protonman $plain_version"
	actual_bundled=$("$bundled_cli" --version 2>/dev/null) || die "bundled Protonman runtime failed version verification"
	[ "$actual_bundled" = "$expected_cli" ] ||
		die "bundled Protonman runtime version mismatch: got '$actual_bundled', want '$expected_cli'"

	install_desktop_bundle "$desktop_dir" "$BIN_DIR"
	if [ "$INSTALL_OS" = "linux" ]; then
		install_linux_desktop_integration "$desktop_dir" "$BIN_DIR"
	fi
	installed_desktop=$("$BIN_DIR/protonman-desktop" --version 2>/dev/null) || die "installed desktop launcher failed verification"
	[ "$installed_desktop" = "$expected_desktop" ] || die "installed desktop version mismatch: $installed_desktop"
	installed_runtime=$("$BIN_DIR/libexec/protonman" --version 2>/dev/null) || die "installed bundled runtime failed verification"
	[ "$installed_runtime" = "$expected_cli" ] || die "installed bundled runtime version mismatch: $installed_runtime"

	printf 'Installed %s to %s/protonman-desktop (runtime: %s/libexec/protonman)\n' "$expected_desktop" "$BIN_DIR" "$BIN_DIR"
}

parse_args() {
	while [ "$#" -gt 0 ]; do
		case "$1" in
		--version)
			[ "$#" -ge 2 ] || die "--version requires a value"
			VERSION=$2
			shift 2
			;;
		--bin-dir)
			[ "$#" -ge 2 ] || die "--bin-dir requires a value"
			BIN_DIR=$2
			shift 2
			;;
		--desktop)
			INSTALL_DESKTOP=1
			shift
			;;
		-h | --help)
			usage
			exit 0
			;;
		*) die "unknown argument: $1" ;;
		esac
	done
}

main() {
	parse_args "$@"
	require_command curl
	require_command tar
	require_command awk
	require_command grep
	require_command sed
	require_command uname
	require_command mktemp

	[ -n "$BIN_DIR" ] || die "install directory is empty; set --bin-dir or PROTONMAN_INSTALL_DIR"
	if [ -z "$VERSION" ]; then
		VERSION=$(resolve_latest_version)
	fi
	validate_version "$VERSION"

	os=$(detect_os)
	arch=$(detect_arch)
	INSTALL_OS=$os
	case "$os/$arch" in
	linux/amd64 | darwin/arm64) ;;
	*) die "unsupported platform: $os/$arch (supported: linux/amd64, darwin/arm64)" ;;
	esac
	plain_version=${VERSION#v}
	if [ "$INSTALL_DESKTOP" = 1 ]; then
		archive_name="protonman-desktop_${plain_version}_${os}_${arch}.tar.gz"
	else
		archive_name="protonman_${plain_version}_${os}_${arch}.tar.gz"
	fi
	TMP_DIR=$(mktemp -d 2>/dev/null || mktemp -d -t protonman-install) || die "could not create temporary directory"
	archive_path="$TMP_DIR/$archive_name"
	checksums_path="$TMP_DIR/checksums.txt"

	if [ "$INSTALL_DESKTOP" = 1 ]; then
		printf 'Installing Protonman Desktop %s for %s/%s...\n' "$plain_version" "$os" "$arch"
	else
		printf 'Installing Protonman %s for %s/%s...\n' "$plain_version" "$os" "$arch"
	fi
	download_release_asset "$archive_name" "$archive_path"
	download_release_asset "checksums.txt" "$checksums_path"
	verify_checksum "$archive_path" "$checksums_path" "$archive_name"
	if [ "$INSTALL_DESKTOP" = 1 ]; then
		install_desktop_release "$archive_path" "$plain_version"
	else
		install_cli_release "$archive_path" "$plain_version"
	fi
	case ":${PATH:-}:" in
	*":$BIN_DIR:"*) ;;
	*)
		if [ "$INSTALL_DESKTOP" = 1 ]; then
			printf 'Add %s to PATH to run protonman-desktop from your shell.\n' "$BIN_DIR"
		else
			printf 'Add %s to PATH to run protonman from your shell.\n' "$BIN_DIR"
		fi
		;;
	esac
}

if [ "${PROTONMAN_INSTALLER_SOURCE_ONLY:-0}" != "1" ]; then
	main "$@"
fi
