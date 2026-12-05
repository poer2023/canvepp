#!/bin/sh
set -eu

usage() {
  printf '%s\n' 'Usage: scripts/build-iphone.sh ios|ios_simulator [-team TEAM_ID] [-output DIR]' >&2
  exit 2
}

target=${1:-}
case "$target" in
  ios|ios_simulator) shift ;;
  *) usage ;;
esac

team=
output=
while [ "$#" -gt 0 ]; do
  [ "$#" -ge 2 ] && [ -n "$2" ] || usage
  case "$1" in
    -team) team=$2 ;;
    -output) output=$2 ;;
    *) usage ;;
  esac
  shift 2
done

cd "$(dirname "$0")/.."
staging=$(mktemp -d /tmp/canvepp-nsgo-ios.XXXXXX)
trap 'rm -rf "$staging"' EXIT
modfile=$(python3 scripts/prepare-nsgo.py "$staging/sdk")
export GOFLAGS="${GOFLAGS:-} -modfile=$modfile"

cd iphone
set -- -target "$target"
if [ -n "$team" ]; then
  set -- "$@" -team "$team"
fi
if [ -n "$output" ]; then
  set -- "$@" -output "$output"
fi
go tool nsgo build "$@"
