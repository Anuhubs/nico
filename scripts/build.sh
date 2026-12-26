#!/usr/bin/env bash
# Builds the downloads for every system into dist/.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:-$(git describe --tags --always 2>/dev/null || echo dev)}"
rm -rf dist && mkdir dist

# Collect the licences of the libraries inside the program.
notices=dist/THIRD_PARTY_LICENSES.txt
{
  printf 'GeoKeep contains the software below.\n\n==== Go standard library ====\n\n'
  cat "$(go env GOROOT)/LICENSE"
  for os in windows darwin linux; do
    GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' .
  done | sort -u | while IFS='|' read -r path ver dir; do
    printf '\n==== %s %s ====\n\n' "$path" "$ver"
    find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'NOTICE*' -o -iname 'COPYING*' \) -exec cat {} +
  done
} > "$notices"

build() {
  local os=$1 arch=$2 label=$3 exe=geokeep dir
  [ "$os" = windows ] && exe=geokeep.exe
  dir="dist/geokeep-$label"
  mkdir "$dir"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dir/$exe" .
  cp LICENSE PRIVACY.md README.md "$notices" "$dir/"
  (cd dist && zip -qr "geokeep-$label.zip" "geokeep-$label")
  rm -r "$dir"
}
build windows amd64 windows
build windows arm64 windows-arm
build darwin arm64 mac-apple-silicon
build darwin amd64 mac-intel
build linux amd64 linux
build linux arm64 linux-arm
rm "$notices"
(cd dist && sha256sum ./*.zip | sed 's|\./||' > SHA256SUMS)
ls -lh dist
