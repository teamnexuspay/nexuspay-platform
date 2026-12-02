#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROFILE=local
MODE=all

while (($#)); do
  case "$1" in
    --build-only) MODE=build ;;
    --run-only) MODE=run ;;
    --profile)
      (($# >= 2)) || { echo "--profile requires local|mock|demo|prod" >&2; exit 2; }
      PROFILE="$2"
      shift
      ;;
    *) echo "usage: $0 [--build-only|--run-only] [--profile local|mock|demo|prod]" >&2; exit 2 ;;
  esac
  shift
done

case "$PROFILE" in
  local|mock|demo|prod) ;;
  *) echo "profile must be local, mock, demo or prod" >&2; exit 2 ;;
esac

cd "$ROOT"
BIN="$ROOT/build/nexuspay-platform"
if [[ "$MODE" != run ]]; then
  go vet ./...
  go test ./...
  mkdir -p "$ROOT/build"
  CGO_ENABLED=0 go build -trimpath -o "$BIN" ./cmd/platform-ops
fi

if [[ "$MODE" == build ]]; then
  exit 0
fi
if [[ ! -x "$BIN" ]]; then
  echo "binary not found; run without --run-only first" >&2
  exit 1
fi

export NEXUSPAY_PROFILE="$PROFILE"
exec "$BIN" -config "${GATEWAY_CONFIG:-$ROOT/config/gateway-platform.example.json}"
