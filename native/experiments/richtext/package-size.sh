#!/bin/sh
# Compare real release archives with only a link-time probe added in a copy.
set -eu

project=$(CDPATH='' cd -- "$(dirname "$0")/../.." && pwd)
if [ "$#" -gt 1 ]; then
  printf '%s\n' 'Usage: package-size.sh [dist from building the same baseline]' >&2
  exit 2
fi
baseline_dist=${1:-}
if [ -n "$baseline_dist" ]; then
  baseline_dist=$(CDPATH='' cd -- "$baseline_dist" && pwd)
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/canvepp-r1-size.XXXXXX")
trap 'rm -rf "$work"' EXIT
for variant in baseline richtext; do
  if [ "$variant" = baseline ] && [ -n "$baseline_dist" ]; then
    continue
  fi
  mkdir "$work/$variant"
  rsync -a --exclude=/build/ --exclude=/dist/ --exclude=.nsgo/ --exclude='*.syso' "$project/" "$work/$variant/"
  # Reuse the exact pinned archives if the release build downloaded them.
  mkdir -p "$work/$variant/build/runtime"
  for archive in "$project"/build/runtime/codex-*.tgz; do
    if [ -f "$archive" ]; then
      cp "$archive" "$work/$variant/build/runtime/"
    fi
  done
done

cd "$work/richtext"
go mod edit -require=canvepp/native/experiments/richtext@v0.0.0 \
  -replace=canvepp/native/experiments/richtext=./experiments/richtext
cat > r1_experiment_link.go <<'GO'
package main

import (
    "os"

    "canvepp/native/experiments/richtext"
)

func init() {
    if os.Getenv("CANVEPP_R1_PACKAGE_PROBE") == "1" {
        richtext.Run()
        os.Exit(0)
    }
}
GO
# Populate the temporary parent module's requirements and sums from the probe.
go list -mod=mod -deps . > /dev/null

build() (
  cd "$work/$1"
  ./scripts/build-macos.sh & macos_job=$!
  ./scripts/build-windows.sh & windows_job=$!
  result=0
  wait "$macos_job" || result=1
  wait "$windows_job" || result=1
  exit "$result"
)
baseline_job=
if [ -z "$baseline_dist" ]; then
  baseline_dist="$work/baseline/dist"
  build baseline & baseline_job=$!
fi
build richtext & candidate_job=$!
result=0
if [ -n "$baseline_job" ]; then
  wait "$baseline_job" || result=1
fi
wait "$candidate_job" || result=1
test "$result" -eq 0

version=$(sed -n 's/^version: //p' "$project/nsgo.yaml")
python3 - "$baseline_dist" "$work/richtext/dist" "$version" <<'PY'
from pathlib import Path
import sys
import zipfile

baseline_dir, candidate_dir = map(Path, sys.argv[1:3])
prefix = f"CanveppNative-{sys.argv[3]}"


def binary_size(archive):
    with zipfile.ZipFile(archive) as z:
        return next(
            item.file_size for item in z.infolist()
            if item.filename.endswith(("/Contents/MacOS/Canvepp Native", "/Canvepp Native.exe"))
        )


for suffix in ("macos-arm64.zip", "windows-x64.zip", "windows-x64-setup.exe"):
    name = f"{prefix}-{suffix}"
    baseline, candidate = baseline_dir / name, candidate_dir / name
    before, after = baseline.stat().st_size, candidate.stat().st_size
    print(f"{baseline.name}: baseline={before} candidate={after} delta={after-before} bytes")
    if baseline.suffix == ".zip":
        before, after = binary_size(baseline), binary_size(candidate)
        print(f"  app executable: baseline={before} candidate={after} delta={after-before} bytes")
PY
