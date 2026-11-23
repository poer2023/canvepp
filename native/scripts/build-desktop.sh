#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
case "${1:-}" in
  macos) target=macos_arm64; runtime=darwin-arm64; platform=macos-arm64 ;;
  windows) target=windows_x64; runtime=win32-x64; platform=windows-x64 ;;
  *) printf '%s\n' 'Usage: scripts/build-desktop.sh macos|windows' >&2; exit 2 ;;
esac

name="Canvepp Native"
version=$(sed -n 's/^version: //p' nsgo.yaml)
identity=app.canvepp.native
staging=$(mktemp -d /tmp/canvepp-nsgo-build.XXXXXX)
trap 'rm -rf "$staging"' EXIT
modfile=$(python3 scripts/prepare-nsgo.py "$staging/sdk")
export GOFLAGS="${GOFLAGS:-} -modfile=$modfile -tags=canvepp_desktop"

distribution="$staging/$name-$version-$target"
output="CanveppNative-$version-$platform"
go tool nsgo build -target "$target" -output "$staging"
if [ "$1" = macos ]; then
  app="$distribution/$name.app"
  # Include the Apple event tap, Pinterest host, PDF and Adobe native bridges.
  pkg=github.com/nsgo-dev/nsgo/core
  flags="-X '$pkg.appName=$name' -X $pkg.appID=$identity -X $pkg.appVersion=$version -X $pkg.appBuild=$version"
  CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$flags" -o "$app/Contents/MacOS/$name" .
  payload="$app/Contents/Resources"
else
  payload="$distribution"
fi

python3 scripts/prepare-codex.py "$runtime"
mkdir -p "$payload/Licenses/documents" dist
cp -R "build/runtime/$runtime" "$payload/runtime"
cp scripts/licenses/*.txt "$payload/Licenses/"
cp scripts/licenses/documents/*.txt "$payload/Licenses/documents/"
cp assets/lucide-LICENSE assets/go-pinyin-LICENSE "$payload/Licenses/"

if [ "$1" = macos ]; then
  codesign --force --deep --sign - "$app"
  codesign --verify --deep --strict "$app"
  ditto -c -k --norsrc --noextattr --keepParent "$app" "$staging/$output.zip"
else
  python3 -m zipfile -c "$staging/$output.zip" "$distribution"
  makensis -V2 -INPUTCHARSET UTF8 "-DPAYLOAD=$payload" "-DCANVEPP_VERSION=$version" \
    "-DOUTPUT=$staging/$output-setup.exe" scripts/windows-installer.nsi
  mv "$staging/$output-setup.exe" "dist/$output-setup.exe"
fi
mv "$staging/$output.zip" "dist/$output.zip"
