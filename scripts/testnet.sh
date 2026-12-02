#!/usr/bin/env bash
# Run the nexuspay chaincode on Drunix's two-organisation test network, with YugabyteDB as the
# state database. Org1 plays the operator (hub) and the Source IPS, Org2 the Destination IPS.
# Usage: scripts/testnet.sh up | deploy | down
#   DATABASE   state database for the peers (default: yugabyte; Drunix's network.sh -s)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TN="${DRUNIX_TEST_NETWORK:-$HERE/../drunix-network/test-network}"
CHANNEL="nexuspay"
DATABASE="${DATABASE:-yugabyte}"

if [[ ! -x "$TN/network.sh" ]]; then
  echo "Drunix test network not found at $TN; set DRUNIX_TEST_NETWORK to the external test-network directory" >&2
  exit 1
fi

case "${1:-}" in
  up)
    (cd "$TN" && ./network.sh up createChannel -c "$CHANNEL" -s "$DATABASE") ;;
  deploy)
    # Chaincode as a service: builds ./Dockerfile (cmd/chaincode) and starts one container per
    # peer. Default endorsement (majority of two = both orgs); private data per IPS.
    (cd "$TN" && ./network.sh deployCCAAS -c "$CHANNEL" -ccn nexuspay -ccp "$HERE" \
      -cccg "$HERE/collections/collections_testnet.json") ;;
  down)
    (cd "$TN" && ./network.sh down) ;;
  *)
    echo "usage: $0 up | deploy | down" >&2; exit 2 ;;
esac
