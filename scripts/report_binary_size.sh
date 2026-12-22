#!/bin/sh

set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
report_dir=$(mktemp -d "${TMPDIR:-/tmp}/protonman-size.XXXXXX")
trap 'rm -rf "$report_dir"' EXIT HUP INT TERM

goos=${GOOS:-$(go env GOOS)}
goarch=${GOARCH:-$(go env GOARCH)}
include_desktop=${SIZE_INCLUDE_DESKTOP:-0}
version=${VERSION:-size-report}
ldflags="-s -w -X github.com/phongsathornpt/protonman/packages/shared/buildinfo.version=$version"

build_cli() {
	(cd "$repo_root/apps/cli" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build \
		-trimpath -ldflags "$ldflags" \
		-o "$report_dir/protonman" ./cmd/protonman)
}

print_size() {
	name=$1
	path=$2
	bytes=$(wc -c < "$path" | tr -d '[:space:]')
	compressed=$(gzip -c "$path" | wc -c | tr -d '[:space:]')
	awk -v name="$name" -v bytes="$bytes" -v compressed="$compressed" \
		'BEGIN { printf "%-24s %10d bytes (%6.2f MiB), gzip %10d bytes (%6.2f MiB)\n", name, bytes, bytes / 1048576, compressed, compressed / 1048576 }'
}

print_archive_size() {
	name=$1
	path=$2
	bytes=$(wc -c < "$path" | tr -d '[:space:]')
	awk -v name="$name" -v bytes="$bytes" \
		'BEGIN { printf "%-24s %10d bytes (%6.2f MiB)\n", name, bytes, bytes / 1048576 }'
}

cd "$repo_root"
printf 'target: %s/%s\n' "$goos" "$goarch"
build_cli
print_size cli "$report_dir/protonman"

if [ "$include_desktop" = 1 ]; then
	desktop_tags="desktop_wails"
	cgo_ldflags="${CGO_LDFLAGS:-}"
	case "$goos" in
		linux)
			desktop_tags="desktop_wails,gtk3"
			;;
		darwin)
			swift_ldflags=$(swiftc -print-target-info 2>/dev/null | sed -n 's/^[[:space:]]*"\([^"]*\/swift\/macosx\)".*/-L\1/p' | sort -u | tr '\n' ' ')
			if [ -n "$swift_ldflags" ]; then
				cgo_ldflags="${cgo_ldflags:+$cgo_ldflags }$swift_ldflags"
			fi
			;;
	esac
	(cd "$repo_root/apps/desktop" && CGO_ENABLED=1 CGO_LDFLAGS="$cgo_ldflags" GOOS="$goos" GOARCH="$goarch" go build \
		-tags "$desktop_tags" -trimpath -ldflags "$ldflags" \
		-o "$report_dir/protonman-desktop" ./cmd/protonman-desktop-wails)
	print_size desktop "$report_dir/protonman-desktop"
	mkdir -p "$report_dir/package/libexec"
	cp "$report_dir/protonman" "$report_dir/package/libexec/protonman"
	cp "$report_dir/protonman-desktop" "$report_dir/package/protonman-desktop"
	tar -czf "$report_dir/desktop.tar.gz" -C "$report_dir/package" protonman-desktop libexec/protonman
	print_archive_size desktop-package "$report_dir/desktop.tar.gz"
fi
