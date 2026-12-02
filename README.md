# NexusPay Platform

The scheme operator and Hyperledger Fabric network for NexusPay. This Go repository owns the NexusPay chaincode, channel and private-data configuration, seed reference data, network-generation scripts, scheme operations and Service Desk APIs, daily camt.054/FXP report generation, and (when configured) the operator's destination event/timer worker.

The platform and both gateways use the same `nexuspay` channel and `nexuspay` chaincode. Only this repository packages and deploys chaincode. The network itself runs on the Drunix Hyperledger Fabric fork; the fork is intentionally not vendored here. Configure `DRUNIX_TEST_NETWORK` to point to its `test-network/` directory for local network scripts.

## Repositories and participants

| Component | Responsibility |
|---|---|
| `nexuspay-platform` (this repository) | Fabric network configuration and chaincode, scheme operations and reports, Service Desk API, optional operator timer worker |
| `source-gateway` | Source IPS and FXP APIs, payment/quote/rate entry, source-side delivery and signed FXP callbacks |
| `destination-gateway` | Destination IPS APIs, destination-side delivery and the 60-second `ExpireDue` timer when configured as timer owner |
| Source IPS operator | Calls source-gateway; receives source-side payment and lookup results |
| Destination IPS operator | Calls destination-gateway; receives pacs.008, camt.056, and related requests |
| FXP | Publishes rates and receives signed payment-completed callbacks from source-gateway |

The platform also delivers to the participant services configured in `config/gateway-platform.example.json`. Production addresses are configuration, not request input:

* Source IPS: `http://source-ips-operator-backend.source-ips-operator:8082`
* Destination IPS: `http://destination-ips-operator-backend.destination-ips-operator:8085`
* FXP: `http://fxp-backend.fxp:8080`

### Shared Go packages

`internal/gateway/core` and `internal/nexus` are shared Go source with the two gateway repositories. The platform keeps its copy under `internal/`; the gateway repositories must keep identical copies and change them together. If the team prefers, publish these packages as a versioned Go module and import that shared module. The copies are not separate implementations.

## Modes

Set `NEXUSPAY_PROFILE` to `local`, `mock`, `demo`, or `prod`.

| Profile | Operational/off-ledger store | Ledger | Participants |
|---|---|---|---|
| `local` | In-memory | Shared Fabric test network (`scripts/testnet.sh`) | Real configured URLs |
| `mock` | In-memory | In-memory implementation of the chaincode API | No participant calls |
| `demo` | YugabyteDB YSQL | Shared Fabric ledger | Real configured URLs, demo traffic |
| `prod` | YugabyteDB YSQL | Shared Fabric ledger | Real configured URLs |

Demo is a segregated operating mode on the same ledger and code path. Gateways pass the request's `X-Demo-Mode: true` value as the chaincode `demo` transaction context; the chaincode records `demo: true` on payments, quotes, lookups, and reports. Demo-scoped state and indexes use a separate composite-key prefix. Existing ledger records with no `demo` field remain live (`false`). Operational reports and trace/feed APIs accept `?mode=demo|live`; omitted mode means `live`. Do not deploy a demo traffic source without a gateway version that propagates the mode on every participant message.

`X-Test-Mode: true` is for participant-local mock behavior and must be rejected by the gateways; mock traffic must not submit to this Fabric chaincode. The platform's `mock` profile runs without Fabric or participant calls.

### Run a profile

```sh
# Local profile requires the Drunix test network and real participant URLs.
export DRUNIX_TEST_NETWORK=/path/to/drunix-network/test-network
scripts/testnet.sh up
scripts/testnet.sh deploy
./scripts/buildAndRun.sh --profile local

# Standalone platform operations API; no Fabric, database, or participant calls.
NEXUSPAY_PROFILE=mock ./scripts/buildAndRun.sh --profile mock

# Demo and production profiles require DB_URL, DB_USERNAME, DB_PASSWORD,
# REPORT_LINK_SECRET, TLS files, and a reachable shared Fabric peer.
docker compose up -d yugabyte
export NEXUSPAY_PROFILE=demo DB_URL='postgresql://localhost:5433/yugabyte'
export DB_USERNAME=yugabyte DB_PASSWORD='set-in-secret-manager'
export REPORT_LINK_SECRET='set-in-secret-manager'
./scripts/buildAndRun.sh --profile demo
```

Local and mock profiles use the in-memory operational store. Demo and prod profiles connect to YugabyteDB using pgx, run embedded versioned YSQL migrations at startup, and persist event checkpoints and signed report-link state there. The operational store is not the payment ledger: payment, quote, lookup, rate, and status authority remains the shared Fabric chaincode. `compose.yaml` is optional for local demo-like development; local and mock do not need YugabyteDB.

## Build and tests

Go 1.26.11 or newer is required. The source packages and tests are moved from `teamnexuspay/nexuspay-gateway`, branch `phase-5-operations`, directory `nexuspay-network/`. System end-to-end tests are in `integration/e2e`; package tests remain alongside the chaincode and shared packages.

```sh
go vet ./...
go test ./...
go build ./cmd/chaincode ./cmd/platform-ops
python contracts/tools/validate.py
docker build --target operations .
docker build --target chaincode .
```

The CI workflow runs vet, Go tests (including YSQL integration tests against YugabyteDB), builds both binaries and the operations image, validates contract samples, and smoke-tests `/v1/connectivity/heartbeat`, `/healthz`, and `/readyz` on the test-only plain-HTTP listener. The security workflow runs CodeQL for Go and Python, dependency review, govulncheck, and OWASP ZAP baseline. Dependabot checks Go modules, Docker, and GitHub Actions weekly. Workflows are path-filtered to code/config/build changes; documentation-only edits do not run them.

## Configuration

The strict JSON example is [`config/gateway-platform.example.json`](config/gateway-platform.example.json). Kubernetes uses the matching ConfigMap in `k8s/nexuspay-platform/configmap.yaml`.

| Environment variable | Purpose |
|---|---|
| `NEXUSPAY_PROFILE` | `local`, `mock`, `demo`, or `prod`; image default is `demo` |
| `GATEWAY_CONFIG` | Optional path to the platform JSON (default `/etc/nexuspay/platform.json` in the container) |
| `DB_URL` | YugabyteDB YSQL URL (PostgreSQL wire protocol, normally port 5433); required in demo/prod |
| `DB_USERNAME` | YSQL user; required in demo/prod |
| `DB_PASSWORD` | YSQL password; required in demo/prod |
| `REPORT_LINK_SECRET` | Secret used for short-lived signed report download links and feed cursors; use the `reports.secretEnv` JSON setting |
| `CHAINCODE_SERVER_ADDRESS` | Chaincode-as-a-service listen address; omit for peer-launched chaincode |
| `CHAINCODE_ID` | Installed Fabric chaincode package ID when running as a service |
| `CHAINCODE_TLS_DISABLED` | Chaincode service TLS switch; set to `false` to enable TLS |
| `CHAINCODE_TLS_KEY`, `CHAINCODE_TLS_CERT`, `CHAINCODE_CLIENT_CA_CERT` | PEM paths required by chaincode service TLS |
| `DRUNIX_TEST_NETWORK` | External Drunix fork's test-network directory for `scripts/testnet.sh` |

The JSON contains `listen`, TLS server certificate/key and participants CA, Fabric peer address/CA/channel/chaincode, event identity, `identityMsps` (Fabric identities to load; the platform loads only NexusPayMSP), `hub` (NexusPayMSP timer identity), `timerOwner` (`platform`, `destination`, or `none`), org MSP roles and SHA-256 client-certificate fingerprints, participant endpoints, delivery mTLS files, event checkpoint namespace, and report-link base URL/secret environment-variable name. Populate each `clientCertSha256` list with the participant certificate fingerprints before deployment; empty lists deny participant API access. Never put private keys, certificates, real fingerprints, or credentials in the JSON or Git.

For CI and ZAP only, `-plain-http` enables HTTP. It is rejected when `NEXUSPAY_PROFILE=prod`. The default listener uses TLS 1.2+; participant API routes require a verified client certificate, while Kubernetes health probes can access `/healthz` and `/readyz` without one.

## Platform deployment

The operations API listens on TLS port **8445**. `/healthz` is liveness; `/readyz` checks both the ledger and operational database. Use `k8s/nexuspay-platform/` for the namespace, deployment, ClusterIP service, ExternalSecret, and participant/Fabric ConfigMap.

`Dockerfile` builds static non-root distroless images with `operations` and `chaincode` targets. The chaincode target is the only one used to deploy chaincode. `buildspec.yml` builds and pushes `135002446852.dkr.ecr.ap-southeast-2.amazonaws.com/nexuspay/nexuspay-platform:<commit>` and emits `imagedefinitions.json`. The Kubernetes deployment starts at one replica so the optional operator timer has exactly one owner; set `timerOwner` to `destination` and leave platform timer ownership disabled if a single destination-gateway replica owns `ExpireDue`.

The public repository contains only cryptogen configuration templates, never generated keys or crypto material. Network peers/orderers and test-network scripts are provided by the separately managed Drunix fork; this repository points to that network and does not copy Fabric fork code or CI.
