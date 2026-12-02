#!/usr/bin/env bash
# Generates crypto material (cryptogen) and the "nexuspay" channel genesis block (configtxgen)
# for the full NexusPay network into ../build/. Needs the Drunix tools on PATH:
#   make configtxgen cryptogen      (from the repository root; binaries land in build/bin)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$HERE/build"
CHANNEL="${CHANNEL:-nexuspay}"

for tool in cryptogen configtxgen; do
  command -v "$tool" >/dev/null || { echo "$tool not found; run 'make $tool' in the repository root and add build/bin to PATH" >&2; exit 1; }
done

rm -rf "$OUT/organizations" "$OUT/channel-artifacts"
mkdir -p "$OUT/channel-artifacts"
for org in orderer nexuspay sourceips destinationips fxp sourcesap destinationsap; do
  echo "crypto material: $org"
  cryptogen generate --config="$HERE/organizations/cryptogen/crypto-config-$org.yaml" --output="$OUT/organizations" >/dev/null
done

echo "channel genesis block: $CHANNEL"
FABRIC_CFG_PATH="$HERE/configtx" configtxgen -profile NexusPayChannel \
  -outputBlock "$OUT/channel-artifacts/$CHANNEL.block" -channelID "$CHANNEL"
echo "done: $OUT"
