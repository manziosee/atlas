<div align="center">

<img src="docs/assets/atlas-logo.svg" width="120" alt="Atlas logo"/>

# Atlas

**A distributed edge service-discovery system in Go, with a web console.**
Nodes find each other through a SWIM-style gossip protocol, without a central
database or a leader. When a node dies, the rest of the cluster knows within
seconds. The **Atlas Console** shows which services are ready, across every
node, and lets you operate them from the browser.

[![CI](https://github.com/manziosee/atlas/actions/workflows/ci.yml/badge.svg)](https://github.com/manziosee/atlas/actions/workflows/ci.yml)
[![CodeQL](https://github.com/manziosee/atlas/actions/workflows/codeql.yml/badge.svg)](https://github.com/manziosee/atlas/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/manziosee/atlas/badge)](https://securityscorecards.dev/viewer/?uri=github.com/manziosee/atlas)
[![Go Report Card](https://goreportcard.com/badge/github.com/manziosee/atlas)](https://goreportcard.com/report/github.com/manziosee/atlas)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)

</div>

---

## Live demo

A two-node Atlas cluster runs on Fly.io in Paris (`cdg`). It is a public
demo, not a production service, and its demo data may be reset at any time.

| What | Link |
|------|------|
| **Console** | Open the [Atlas Console](#atlas-console) and choose **Explore the live demo** (no token needed) |
| Liveness | [atlas-edge.fly.dev/healthz](https://atlas-edge.fly.dev/healthz) |
| Readiness | [atlas-edge.fly.dev/readyz](https://atlas-edge.fly.dev/readyz) |
| API reference | [`api/v1/openapi.yaml`](api/v1/openapi.yaml) |

The demo token `atlas-demo-read-only-public-token-2027` is published on
purpose. It has the `read` scope only and expires on 2027-10-23, so any write
returns `403 insufficient_scope`. The console uses it automatically for the
demo, through a same-origin proxy, and never asks you for it.

Query the live cluster from a terminal:

```bash
export ATLAS=https://atlas-edge.fly.dev
export TOKEN=atlas-demo-read-only-public-token-2027

curl -s -H "Authorization: Bearer $TOKEN" $ATLAS/v1/members            # both nodes, alive
curl -s -H "Authorization: Bearer $TOKEN" "$ATLAS/v1/services?tag=demo&limit=2"
curl -s -H "Authorization: Bearer $TOKEN" "$ATLAS/v1/lookup/payments?tag=primary"
curl -sN -H "Authorization: Bearer $TOKEN" "$ATLAS/v1/events"           # live event stream; Ctrl-C to stop
```

```json
{
  "id": "demo-payments-1",
  "name": "payments",
  "node_id": "80727dc6495528",
  "address": "10.20.0.11:8443",
  "region": "cdg",
  "version": "2.3.1",
  "tags": ["demo", "primary"],
  "health": "unknown",
  "revision": 1
}
```

The `atlas-api` services are the two nodes' own HTTP APIs, registered with
real health checks, so they show as `healthy`. The `payments` and `catalog`
entries are sample records with no health check, so they stay `unknown`.
To try registration, updates and failure handling, run your own cluster with
the [walkthrough](#walkthrough-a-service-from-registration-to-failover) below.

## Table of contents

- [Live demo](#live-demo)
- [Why Atlas](#why-atlas)
- [Tech stack](#tech-stack)
- [Architecture](#architecture)
- [Security](#security)
- [Quick start](#quick-start)
- [Terraform](#terraform)
- [Atlas Console](#atlas-console)
- [Walkthrough: a service from registration to failover](#walkthrough-a-service-from-registration-to-failover)
- [Configuration](#configuration)
- [Deploy](#deploy)
- [Observability](#observability)
- [Project layout](#project-layout)
- [Roadmap](#roadmap)
- [Contributing](#contributing)

## Why Atlas

Picture 50 servers spread across the world. Atlas does not ask a central
database where services live. Instead, **every node learns about every other
node through gossip**:

- **No single point of failure.** There is no leader, no quorum and no
  central registry.
- **Local reads.** Every lookup is answered from the node's own memory.
- **Fast failure detection.** SWIM-style randomized probes, indirect
  `ping-req` checks, suspicion and refutation.
- **Partition tolerant.** Each region keeps working during a network split
  and converges once the network heals.

The design is inspired by systems such as HashiCorp's memberlist (Lifeguard)
and Fly.io's Corrosion. Atlas is its own implementation, written from first
principles.

## Tech stack

<table>
<tr>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/go/00ADD8" width="44" alt="Go"/><br/><b>Go 1.26+</b><br/><sub>core runtime</sub></td>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/docker/2496ED" width="44" alt="Docker"/><br/><b>Docker</b><br/><sub>distroless images</sub></td>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/kubernetes/326CE5" width="44" alt="Kubernetes"/><br/><b>Kubernetes</b><br/><sub>StatefulSet + Kustomize</sub></td>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/flydotio/8B5CF6" width="44" alt="Fly.io"/><br/><b>Fly.io</b><br/><sub>multi-region edge</sub></td>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/prometheus/E6522C" width="44" alt="Prometheus"/><br/><b>Prometheus</b><br/><sub>metrics + alerts</sub></td>
<td align="center" width="110"><img src="https://cdn.simpleicons.org/grafana/F46800" width="44" alt="Grafana"/><br/><b>Grafana</b><br/><sub>dashboards</sub></td>
</tr>
<tr>
<td align="center"><img src="https://cdn.simpleicons.org/letsencrypt/003A70" width="44" alt="TLS"/><br/><b>TLS 1.3 / mTLS</b><br/><sub>API transport</sub></td>
<td align="center"><img src="https://cdn.simpleicons.org/githubactions/2088FF" width="44" alt="GitHub Actions"/><br/><b>GitHub Actions</b><br/><sub>CI/CD</sub></td>
<td align="center"><img src="https://cdn.simpleicons.org/sigstore/2E2F71" width="44" alt="Sigstore"/><br/><b>Sigstore</b><br/><sub>signed releases</sub></td>
<td align="center"><img src="https://cdn.simpleicons.org/sqlite/003B57" width="44" alt="SQLite"/><br/><b>SQLite</b><br/><sub>persistent service registry</sub></td>
<td align="center"><img src="https://img.shields.io/badge/gRPC-244c5a?style=flat" height="28" alt="gRPC"/><br/><b>gRPC</b><br/><sub>service registry API</sub></td>
<td align="center"><img src="https://cdn.simpleicons.org/openssl/721412" width="44" alt="Crypto"/><br/><b>AES-256-GCM</b><br/><sub>gossip encryption</sub></td>
</tr>
</table>

| Layer | Technology | Why |
|-------|-----------|-----|
| Language | **Go** (stdlib-first) | Goroutines and channels fit protocol loops; one static binary. |
| Gossip transport | **UDP** + **AES-256-GCM** | Connectionless, cheap per-peer messages; authenticated encryption. |
| Control API | **net/http** (TLS 1.3, HTTP/2) | Stdlib routing (Go 1.22+ patterns), no framework attack surface. |
| Logging | **log/slog** (JSON) | Structured logs, ready for Loki/ELK. |
| Metrics | **Prometheus client_golang** | Industry standard; private registry. |
| Containers | **Distroless static, nonroot** | No shell, no package manager, UID 65532. |
| Orchestration | **Kubernetes + Kustomize**, **Fly.io Machines** | Local → cluster → global edge. |
| Supply chain | **CodeQL, govulncheck, gitleaks, Grype, Dependabot, Scorecard, Cosign, SLSA provenance, SBOM** | Every link of the chain is checked. |

**Runtime dependencies:** Prometheus client, `golang.org/x/time`, gRPC, and
pure-Go SQLite (`modernc.org/sqlite`). The remaining application code uses the
Go standard library.

## Architecture

```mermaid
flowchart LR
  subgraph JNB["🌍 Johannesburg"]
    n1((node))
  end
  subgraph FRA["🌍 Frankfurt"]
    n2((node))
  end
  subgraph SIN["🌏 Singapore"]
    n3((node))
  end
  subgraph IAD["🌎 Virginia"]
    n4((node))
  end
  n1 <-. "encrypted UDP gossip + periodic TCP full-state sync" .-> n2
  n2 <-.-> n3
  n3 <-.-> n4
  n4 <-.-> n1
  n1 <-.-> n3
  user["👤 Kigali user"] -- "HTTPS: where is api-service?" --> n1
```

Each node runs the same binary with two planes:

```mermaid
flowchart TB
  peers(("peers")) <== "UDP + TCP :7946<br/>AES-256-GCM" ==> T
  subgraph atlas-node
    T["transport<br/>decrypt → drop forged"] <--> M["membership<br/>SWIM probe · suspect · refute · gossip"]
    H["HTTP API :8080<br/>TLS 1.3 · rate limit · bearer/mTLS"] -. reads .-> M
    X["metrics :9090"]
  end
  cli(("atlas-cli")) ==> H
  prom(("Prometheus")) --> X
```

**How failure detection works:**

1. Each node pings one random member every `PROBE_INTERVAL`.
2. If the direct ping does not get an ack during the first half of
   the current local-health-adjusted deadline, the node asks up to three other
   alive members to ping the target (`ping-req`). The helper forwards the
   target's ack back to the requester. The target is marked **suspect** only
   if neither direct nor indirect probing succeeds before that deadline.
   Missed probes raise a bounded local health score and lengthen later
   deadlines up to 9x `PROBE_TIMEOUT`; successful probes lower the score.
3. The suspicion spreads by gossip. If the suspect is alive, it **refutes** by
   raising its *incarnation number*, and the higher number always wins.
4. A suspect that does not refute within `SUSPICION_TIMEOUT` is declared
   **dead**.
5. Updates piggyback on pings and on gossip to `FANOUT` random peers, with
   periodic authenticated TCP push-pull of the full membership view every
   tenth gossip round. UDP gossip stays MTU-bounded; TCP sync accepts at most
   16 MiB per encrypted snapshot. This lets late joiners and recovering
   partitions reconcile views larger than a datagram.

The full internals are in **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)**
(state machine, sequence diagrams, wire format). The decisions are recorded
in **[docs/adr/](docs/adr/)**.

## Security

Atlas assumes the network between regions is hostile.

| Layer | Controls |
|-------|----------|
| **Gossip** | AES-256-GCM on every datagram, with forged packets dropped *before* parsing. AAD protocol binding, a replay window (`MAX_CLOCK_SKEW`) and a rotatable keyring (1 primary + 3 decrypt-only keys). Bounded sizes and member counts. |
| **API** | TLS 1.3 only, with optional mTLS and certificate hot reload. Bearer tokens are stored as SHA-256 digests and compared in constant time. Per-IP rate limiting honors forwarded client addresses only from configured trusted proxy CIDRs. Slowloris timeouts, header/body caps and strict security headers. |
| **Config** | Fails closed: no gossip key, no tokens, weak tokens, or production without TLS each stop startup. Secrets never appear in logs. |
| **Container** | Distroless, non-root, read-only root FS, `cap_drop: ALL`, `no-new-privileges`, resource limits, ports bound to localhost in compose. |
| **Kubernetes** | Pod Security `restricted`, default-deny NetworkPolicies, no SA token, seccomp `RuntimeDefault`, PDB, topology spread. |
| **Supply chain** | CodeQL, govulncheck, gitleaks, a Grype CVE gate, Dependabot and OpenSSF Scorecard. Releases are signed with **Cosign** (keyless) and ship with an **SBOM** and **SLSA provenance**. |

The threat model, known limitations and how to report a vulnerability are in
**[SECURITY.md](SECURITY.md)**.

## Quick start

### One container, no setup

```bash
docker run --rm -p 8080:8080 -p 5353:5353/udp ghcr.io/manziosee/atlas:edge
```

With nothing configured, the node starts in **dev mode**. It generates a gossip
key and an API token, then prints the token and a `curl` example. It also
turns on DNS on port 5353 and allows browser calls from any origin, so the
[Atlas Console](#atlas-console) can connect. Set `ATLAS_CONSOLE_URL` and the
banner prints a one-click console link with the node and token filled in.
Mount a volume on `/data` to keep the same token across restarts.

Dev mode switches itself off as soon as anything real is configured:
`ATLAS_ENV=production`, a gossip key, API tokens or credentials, or seeds.
A real deployment that forgets one secret therefore still fails at startup
rather than running with generated ones. `ATLAS_DEV=false` turns dev mode off
explicitly.

`:edge` is built from every push to `main`. Release tags publish `:latest`
and versioned images.

### Register containers without code changes

`atlas-agent`, which ships in the same image, watches the Docker socket and
registers every container labeled `atlas.name=<service>`. It handles health,
draining on stop and removal on exit. See
**[docs/DOCKER_AGENT.md](docs/DOCKER_AGENT.md)** and the runnable example in
[`deploy/docker-agent/`](deploy/docker-agent/compose.yaml).

```bash
docker run -d --label atlas.name=payments --label atlas.health=/healthz payments:1.4.2
```

### Three-node cluster

**Prerequisites:** Docker (with Compose v2), Go 1.26+ (for local builds),
OpenSSL and Bash (Git Bash works on Windows).

```bash
git clone https://github.com/manziosee/atlas && cd atlas

# 1. Create .env with freshly generated secrets (gossip key, API token, Grafana password)
./scripts/gen-secrets.sh

# 2. Start a 3-node cluster with Prometheus and Grafana
docker compose up --build -d

# 3. Ask any node about the cluster
export $(grep -E '^ATLAS_TOKEN=' .env)
docker compose exec atlas-1 atlas-cli members --addr http://127.0.0.1:8080 --token "$ATLAS_TOKEN"
```

```
ID       ADDRESS       REGION  STATE  INCARNATION    SINCE
atlas-1  atlas-1:7946  local   alive  1792277220551  42s
atlas-2  atlas-2:7946  local   alive  1792277220551  41s
atlas-3  atlas-3:7946  local   alive  1792277220550  41s
```

```bash
# 4. Break something and watch the cluster heal (includes packet loss,
#    latency, link flapping and node failure)
./scripts/chaos.sh 3

# 5. Run the authenticated API load profile (30 seconds by default)
docker compose --profile loadtest run --rm k6

# 6. Register a demo instance and query it through DNS (requires `dig`)
curl -fsS -H "Authorization: Bearer $ATLAS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"demo","address":"10.0.0.25:8080"}' \
  http://127.0.0.1:8081/v1/services
dig @127.0.0.1 -p 5353 demo.atlas A
dig @127.0.0.1 -p 5353 _demo._tcp.atlas SRV
```

| Service | URL |
|---------|-----|
| Node HTTP APIs | http://127.0.0.1:8081 · :8082 · :8083 |
| Node gRPC APIs | 127.0.0.1:8084 · :8085 · :8086 |
| Prometheus | http://127.0.0.1:9091 |
| Grafana | http://127.0.0.1:3000 (user `admin`, password in `.env`) |

The chaos script starts a separate `chaos` Compose profile that applies Linux
`tc netem` rules in the network namespaces of `atlas-1` and `atlas-2`. Only
those short-lived sidecars receive `NET_ADMIN`; the Atlas containers retain
their normal dropped capabilities. The 200 ms delay stays below the default
250 ms direct-probe deadline (`ATLAS_PROBE_TIMEOUT=500ms`, with the direct
probe using half that timeout), so the test exercises routing under measurable
latency rather than intentionally forcing a timeout. The loss and flap checks
allow suspicion but fail on a false dead declaration. Before each impairment the script
waits until every node has reported three alive members and nothing suspect
or dead for ten seconds, so leftover gossip from the earlier kill and
partition rounds is not mistaken for a false declaration; the netem sidecars
are recreated after nodes restart because a restart gives a node a new
network namespace.

**Turn on TLS locally:**

```bash
./scripts/gen-certs.sh                       # local CA + server/client certs
# in .env: ATLAS_TLS_ENABLED=true, ATLAS_HEALTHCHECK_ADDR=https://127.0.0.1:8080
docker compose up -d
atlas-cli members --addr https://127.0.0.1:8081 --ca deploy/certs/ca.crt
```

### Service registry API

All `/v1/*` endpoints require a bearer credential. Reads need the `read`
scope, registry changes need `write`, and `/v1/admin/*` needs `admin`, which
also grants the other two. Scoped credentials have a required RFC3339
`expires_at`, and expired credentials are rejected. The compatibility
`ATLAS_API_TOKENS` setting grants unexpiring admin credentials, so use
`ATLAS_API_CREDENTIALS` for least privilege. The full reference is
[`api/v1/openapi.yaml`](api/v1/openapi.yaml).

Operators can create and revoke runtime credentials from the console or the
admin API. Their bearer tokens are shown only once; nodes persist and replicate
only SHA-256 digests and metadata over authenticated TCP anti-entropy. Static
environment credentials remain operator-managed and cannot be revoked through
the API. All cluster nodes must run a version supporting managed credentials;
changes converge asynchronously. Admin credential changes, backups, and node
evictions are recorded in a node-local audit log retained for 90 days; the
console can export the retained entries as JSON.

Each node persists its registrations in SQLite and replicates them to every
other node over gossip, so any node can answer reads. A registration belongs
to the node that accepted it: that node runs its health checks and applies its
updates. **You can still send any write to any node.** Every node gossips its
API address (`ATLAS_API_ADVERTISE_ADDR`, derived automatically when unset), so
a node that receives an update, heartbeat or delete for another node's service
forwards it to the owner with your own credential and returns the owner's
answer. The owner checks the credential again, so forwarding grants nothing
extra. If the owner is alive but not answering, the response is
`502 owner_unreachable`; if it runs an older version without an API address,
`409 not_owner` with an `owner_node` field.

| Method and path | Purpose |
|-----------------|---------|
| `POST /v1/services` | Register an instance: `name`, `address`, and optionally `id`, `version`, `tags`, plus either `health_check` or `ttl_seconds`. Send an `Idempotency-Key` header or a stable `id` to make retries safe. |
| `GET /v1/services` | List instances, 100 per page by default (`limit` up to 1000). Filter by `name`, `region`, `health`, `version`, `node_id`, and repeated `tag`. Follow `next_cursor` for more. |
| `GET /v1/services/{id}` | Read an instance. The `ETag` header is its revision. |
| `PUT /v1/services/{id}` | Create or fully replace an instance with that ID. |
| `PATCH /v1/services/{id}` | Change some fields, for example `{"draining": true}`. Send `If-Match: "<revision>"` to reject the change if someone else updated it first (`412 precondition_failed`). |
| `POST /v1/services/{id}/heartbeat` | Keep a TTL instance healthy. |
| `DELETE /v1/services/{id}` | Deregister. |
| `POST /v1/nodes/{id}/drain` / `undrain` | Drain, or return to rotation, every instance a node owns, for maintenance. |
| `GET /v1/lookup/{name}` | Select one instance by routing rules (`region`, `failover`, `key`, `tag`, and the per-request `stale`, `latency` and `tolerance` overrides). |
| `GET /v1/services/{id}/history` | Every recorded change to one service, newest first, even after it was deregistered. |
| `GET /v1/history?name=` | Recent changes across services, or for one service name. |
| `GET /v1/node`, `GET /v1/members` | This node, and the cluster as this node sees it. |
| `GET /v1/events` | Membership and registry events as Server-Sent Events, resumable with `Last-Event-ID`. |
| `GET /v1/admin/credentials` | List configured and runtime-managed credentials by fingerprint, scopes and expiry, never the secrets. |
| `POST /v1/admin/credentials` | Create an expiring runtime-managed credential; its token is returned once. |
| `DELETE /v1/admin/credentials/{id}` | Permanently revoke a runtime-managed credential. |
| `GET /v1/admin/audit` | Page through the node-local admin audit log, retained for 90 days. |
| `POST /v1/admin/backup` | Download a consistent SQLite snapshot of this node's registry. |
| `DELETE /v1/admin/nodes/{id}` | Evict a failed node and delete its services. |

**Service lifecycle.** A service is kept honest in one of two ways:
- **Health check:** the owner probes `health_check` on the service address.
  The URL scheme picks the probe:

  | Scheme | Passes when |
  |--------|-------------|
  | `http://`, `https://` | the response is 2xx (redirects are not followed) |
  | `tcp://` | a TCP connection opens |
  | `grpc://`, `grpcs://` | the standard `grpc.health.v1` check answers `SERVING`; an optional path names the gRPC service, as in `grpc://10.0.0.8:9000/payments.v1.API` |

  The first result decides the health of a new service. After that, a slow
  response doesn't flap it: it turns `unhealthy` only after
  `unhealthy_threshold` consecutive failures (default 3) and recovers after
  `healthy_threshold` consecutive passes (default 2). `check_interval_seconds`
  overrides `ATLAS_HEALTH_CHECK_INTERVAL` for one service.
- **TTL:** with `ttl_seconds`, the service calls the heartbeat endpoint itself.
  After one missed TTL period it is marked `unhealthy`; after three it is
  removed, and the next heartbeat returns `404`, telling the client to
  register again.

**Draining.** Set `"draining": true` (with `PATCH`, or `atlas-cli drain ID`)
before stopping an instance for a deploy. It stays registered and keeps its
health, but lookups, DNS and the client load balancers stop sending it new
traffic. Set it back to `false`, or deregister the instance once it has
stopped.

**Node maintenance.** To upgrade or restart a node, drain everything it owns
in one call, then undrain it when it's back:

```bash
atlas-cli drain-node atlas-2 --token "$ATLAS_TOKEN"     # POST /v1/nodes/atlas-2/drain
# upgrade or restart atlas-2
atlas-cli undrain-node atlas-2 --token "$ATLAS_TOKEN"   # POST /v1/nodes/atlas-2/undrain
```

Any node accepts the call and forwards each change to the owner, which needs
the `write` scope. The response counts the instances changed and lists any
whose owner didn't accept the change. It is a one-time action, not a node
setting: instances registered during maintenance are not drained. The
console's **Nodes** page has the same **Drain** and **Undrain** buttons.

If the owning node itself disappears:
- Any node accepts a `DELETE` for its services.
- The lowest-ID live node deletes them on its own after
  `ATLAS_ORPHAN_SERVICE_REAP` (10 minutes by default).
- An admin can act at once with `DELETE /v1/admin/nodes/{id}`.

A registration that reuses the ID of a departed node's service moves it to
the new node.

**Errors.** Every error response is JSON with a stable `code`, a readable
message and the `request_id` that appears in the access log:

```json
{"error":"service revision does not match If-Match","code":"precondition_failed","request_id":"3aca60719acee38e"}
```

Branch on `code`: `not_found`, `not_owner`, `owner_alive`, `owner_unreachable`,
`precondition_failed`, `no_ttl`, `validation_failed`, `invalid_json`,
`unauthorized`, `insufficient_scope`, `rate_limited`, `no_healthy_instance`,
and the others listed in the OpenAPI `Error` schema.

**Events.** `GET /v1/events` streams:
- membership events: `join`, `update`, `reap`
- registry events: `service.registered`, `service.updated`, `service.health`,
  `service.deregistered`

Filter with `kinds=member,service` and `service=<name>`. Every event has an
`id:` line. A client that reconnects with `Last-Event-ID` receives what it
missed from the node's recent backlog. If the gap can't be filled, it gets
`event: reset` and should re-read current state.

To watch this stream in a browser, use the [Atlas Console](#atlas-console).
Nodes no longer embed a dashboard. With `ATLAS_CONSOLE_URL` set, `/` and
`/dashboard` on a node redirect to the console.

`GET /v1/lookup/{name}?region=...&key=...` selects a healthy instance,
preferring the requested region:
- Unknown-health instances are used only when no healthy instance exists.
- Traffic weight is applied after health, stale-owner, region and latency
  filtering. With a `key`, weighted rendezvous hashing keeps each key stable;
  without one, weighted round-robin distributes requests by relative weight.
  Weights are integers from 1 to 1000 (default 1). For a 5% canary, set each
  canary instance to weight 5 and each stable instance to weight 95; when
  running multiple instances per version, keep the version-level total ratio
  in mind. Unhealthy and draining instances are excluded before weighting.
- Unhealthy and draining instances are never returned.

**Region failover.** When `region` has no usable instance, a lookup falls back
to any other region. `failover` controls that instead:

| Query | Regions used, in order |
|-------|------------------------|
| `?region=eu` | `eu`, then any |
| `?region=eu&failover=us,ap` | `eu`, `us`, `ap`, and nowhere else |
| `?region=eu&failover=us,any` | `eu`, `us`, then any |
| `?region=eu&failover=none` | `eu` only, for example to keep data in one region |

If no permitted region has a usable instance, the lookup returns `503
no_healthy_instance`. An instance of unknown health is used only when no
permitted region has a healthy one. The node that answers applies the rule, and
nodes older than this feature ignore `failover`, so upgrade every node before
relying on it to keep traffic in a region. It applies to HTTP lookups, not to
DNS, the typed gRPC API or client-side balancers.

**Routing policies.** Two policies, set per node and overridable per lookup,
decide the rest:

| Policy | Setting / query | Values |
|--------|-----------------|--------|
| Stale records: instances whose owning node isn't alive (their process may be gone, but the record lives until the owner returns or is reaped) | `ATLAS_ROUTING_STALE_POLICY` / `?stale=` | `prefer-live` (default): use them only when no live-owner instance exists. `exclude`: never. `include`: treat them like any other. |
| Latency: measured round-trip time to each owning node | `ATLAS_ROUTING_LATENCY` / `?latency=` | `nearest` (default): only the nearest nodes. `off`: ignore latency. |
| Latency tolerance | `ATLAS_ROUTING_LATENCY_TOLERANCE` / `?tolerance=` | Nodes within this duration of the nearest count as equally near, so load spreads across them (default `5ms`, which absorbs probe jitter between nodes on one network; `0s` routes strictly to the single nearest). |

A node's own instances always count as nearest. DNS answers follow the same
stale-record policy.

**Metadata.** Besides tags, an instance can carry key/value `metadata`, such
as the owning team, protocol or git commit:

```json
{"name": "payments", "address": "10.0.0.7:8443", "metadata": {"team": "payments", "protocol": "grpc"}}
```

Listings and lookups filter on it with `meta=key:value`, repeatable, and an
instance must match every entry: for example
`GET /v1/lookup/payments?meta=protocol:grpc`. Metadata replicates with the
record. A `PATCH` replaces the whole map, like `tags`, and `{}` removes it.

- **Limits:** at most 16 entries, with keys and values totalling 512 bytes.
- **Keys:** letters, digits, `.`, `_`, `-` and `/`.
- **Values:** at most 256 bytes.

The limits keep a record small enough to travel in ordinary gossip packets.

**Webhooks.** For systems that can't keep an event stream open, a node can
POST events to an HTTP endpoint (admin scope):

```bash
curl -X POST -H "Authorization: Bearer $ATLAS_TOKEN" -H "Content-Type: application/json" \
  -d '{"url":"https://hooks.example.com/atlas","kinds":["service"],"service":"payments"}' \
  http://127.0.0.1:8081/v1/admin/webhooks
```

The response includes a signing `secret`, shown only once. Each delivery is the
same JSON as an `/v1/events` event, with these headers:

- `X-Atlas-Event`: the event type;
- `X-Atlas-Delivery`: a unique delivery ID;
- `X-Atlas-Timestamp`: Unix seconds;
- `X-Atlas-Signature`: `sha256=` and the hex HMAC-SHA256, keyed with the
  secret, of `<timestamp>.<body>`.

Verify the signature and reject old timestamps. The Go client's
`atlas.VerifyWebhook` does both.

Delivery behaviour:

- **Retries:** network errors, 5xx, 408 and 429 responses are retried with
  exponential backoff, up to 8 attempts. Other responses fail the delivery
  straight away.
- **Order:** each webhook receives events in order. A slow endpoint never
  delays other webhooks or the event stream.
- **Safety:** redirects are not followed, and link-local addresses such as
  cloud metadata endpoints are refused, even through DNS.
- **Ownership:** a webhook belongs to the node it was created on, which is the
  only node that delivers it, so each event arrives once. For redundancy,
  register the same endpoint on two nodes and deduplicate on the service `id`
  and `revision`.

`GET /v1/admin/webhooks` shows delivery counters, `POST
/v1/admin/webhooks/{id}/test` sends a test event, and the console's Node admin
page manages them.

**History.** Every node records each committed change to a service (registered,
updated, health, deregistered) with the record as it was afterwards. That
includes changes learned from peers, and history survives deregistration. It
keeps up to 100 entries per service for `ATLAS_HISTORY_RETENTION` (7 days by
default). Answer "what changed before the outage?" with
`GET /v1/services/{id}/history`, or `GET /v1/history?name=payments` across a
whole service. A node that merged several revisions at once records only the
latest, so history can differ slightly between nodes.

**gRPC.** The typed `atlas.registry.v1.RegistryService` in
[`api/v1/registry_service.proto`](api/v1/registry_service.proto) mirrors the
HTTP API, including a streaming `Watch`. It's served on `ATLAS_GRPC_ADDR` with
the same credentials and scopes. Generated Go stubs are checked in as package
`github.com/manziosee/atlas/api/v1` (`make proto` regenerates them). Generate
clients for other languages from the same file. The older Struct-based
`atlas.v1.Registry` service ([`api/v1/registry.proto`](api/v1/registry.proto))
still works for existing callers.

```go
conn, _ := grpc.NewClient("atlas:8082", grpc.WithTransportCredentials(creds))
registry := atlasv1.NewRegistryServiceClient(conn)
ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
resp, err := registry.RegisterService(ctx, &atlasv1.RegisterServiceRequest{
	IdempotencyKey: "orders-" + hostname,
	Spec: &atlasv1.ServiceSpec{Name: "orders", Address: "10.0.0.8:8080", TtlSeconds: 15},
})
```

**CLI.** The main commands:
- `atlas-cli services --tag primary --output json` lists every page.
- `atlas-cli lookup NAME --key customer-17` selects an instance.
- `atlas-cli watch --kinds service --service payments` streams events.
- `atlas-cli heartbeat ID`, `atlas-cli drain ID`, `atlas-cli undrain ID` and
  `atlas-cli deregister ID` manage one instance.
- `atlas-cli drain-node NODE` and `atlas-cli undrain-node NODE` drain or
  restore every instance on a node.

Admin commands:
- `atlas-cli credentials` lists credentials.
- `atlas-cli backup -output node.db` downloads a node's registry snapshot.
- `atlas-cli evict NODE` removes a failed node and its services.

### DNS discovery

The node can optionally serve DNS over UDP and TCP. Compose enables it on
`127.0.0.1:5353`; standalone deployments leave it disabled unless
`ATLAS_DNS_ADDR` is set. DNS has no authentication, so bind it only to a
private network or put an access-controlled DNS forwarder in front of it.
Queries return up to eight healthy instances, rotating the answer set across
larger pools. If none are healthy, unknown-health instances are returned.
Unhealthy and deleted instances are never returned. The default TTL is five
seconds. DNS carries no record freshness timestamp; the TTL only controls DNS
caching. Use `GET /v1/services` to inspect each record's `updated_at` value.

| Query | Result |
|-------|--------|
| `payments.atlas. A` / `AAAA` | Matching eligible IPv4 / IPv6 addresses |
| `_payments._tcp.atlas. SRV` | Instance targets and registered ports |
| `payments.eu.atlas. A` | Instances in the `eu` region |
| `_payments._tcp.eu.atlas. SRV` | SRV instances in the `eu` region |

SRV answers for IP-addressed instances include stable Atlas target names and
address glue; those target names also resolve back to the instance address.
Hostname-addressed instances use their registered hostname as the target. DNS
service names and regions must each fit one DNS label (1-63 characters); names
containing dots remain available through the HTTP API. DNS reads each node's
local registry replica; answers converge through Atlas gossip. Set
`ATLAS_DNS_ADDR=0.0.0.0:5353`,
`ATLAS_DNS_ZONE=atlas`, and `ATLAS_DNS_TTL=5s` to enable it. Applications can
use a custom DNS port by pointing a resolver or CoreDNS forward rule at Atlas.

### Envoy (xDS)

A node can act as an Envoy control plane. Set `ATLAS_XDS_ADDR` (for example
`127.0.0.1:18000`) and the node serves the REST form of xDS v3:
`POST /v3/discovery:clusters` (CDS) and `POST /v3/discovery:endpoints` (EDS).
Point Envoy's `cds_config` at it; [`deploy/envoy/envoy.yaml`](deploy/envoy/envoy.yaml)
is a working bootstrap. Every Atlas service becomes an Envoy cluster of the
same name, so routes simply name the service.

Each instance becomes an endpoint:

| Atlas | Envoy |
|-------|-------|
| Region | Endpoint locality (`region`) |
| `traffic_weight` | `load_balancing_weight` |
| Healthy / unknown | `HEALTHY` / `UNKNOWN` (both receive traffic) |
| Unhealthy / draining | `UNHEALTHY` / `DRAINING` |
| Owning node not alive | `DEGRADED`, used only when too few healthy endpoints remain |
| `version`, `metadata`, ID, node | `envoy.lb` filter metadata, for subset load balancing (for example, route a header to `version: 2.0`) |

Envoy requires IP endpoints, so the node resolves hostname addresses when
serving them and sets the endpoint's `hostname`. Envoy polls every second
(`refresh_delay` in the generated clusters), so registrations, health changes
and drains reach Envoy within about a second.

**Security.** Envoy's REST xDS client can't send a bearer token, so the xDS
listener has no token check:

- **Production:** it must bind to loopback, which suits Envoy running as a
  sidecar on the same host, unless `ATLAS_TLS_CLIENT_AUTH=true` requires
  client certificates. The listener uses the node's TLS settings.
- **Development:** any address is allowed, with a warning in the log.

`ATLAS_XDS_CLUSTER` (default `atlas_xds`) must match the name of the static
cluster that points Envoy at the node.

### Python client

The client needs only the standard library and supports bearer auth, custom
CA roots, optional mTLS, and the whole API, including watch streams, admin
calls and an asyncio variant:

```bash
python -m pip install ./clients/python
```

```python
from atlas import AtlasClient, AtlasError

client = AtlasClient("https://atlas.example:8080", token="...", ca_file="ca.crt")

# Safe to retry: the same idempotency key always maps to the same record.
me = client.register("payments", "10.0.0.7:8443", ttl_seconds=15, idempotency_key="payments-host-7")
client.heartbeat(me["id"])                       # call every ~5 s from your service
client.drain(me["id"])                           # before shutting down: stop new traffic

instance = client.lookup("payments", region="eu", key="customer-17")
print(instance["address"])

try:
    client.update(me["id"], version="2.0.0", if_revision=me["revision"])
except AtlasError as err:
    if err.code == "precondition_failed":
        ...                                      # someone changed it first; re-read and retry

for event in client.watch(kinds=["service"], service="payments"):   # reconnects and resumes
    print(event["type"], event["service"]["address"])
```

```python
from atlas import AsyncAtlasClient

client = AsyncAtlasClient("https://atlas.example:8080", token="...")
instance = await client.lookup("payments")
async for event in client.watch(kinds=["member"]):
    print(event["type"], event["member"]["id"], event["member"]["state"])
```

`client.list_services(...)` returns every page, and `iter_services` /
`list_page` give you control over paging. Run the tests against a node with
`make test-python` (set `ATLAS_TEST_ENDPOINT` and an admin `ATLAS_TEST_TOKEN`);
CI runs them against a freshly started node.

The CLI accepts connection defaults from `ATLAS_CLI_CONFIG`, a JSON file with
`addr`, `token`, `ca_file`, `client_cert`, and `client_key` fields. Environment
variables and command flags override file values. Protect the file as a secret
because it may contain the bearer token; use `ATLAS_TOKEN` when you want the
token kept outside the file.

The public Go client lives at `github.com/manziosee/atlas/pkg/atlas`:

```go
client, err := atlas.NewClient("https://atlas.example", token, httpClient)
if err != nil { return err }

me, err := client.RegisterIdempotent(ctx, "payments-"+hostname, atlas.RegisterRequest{
	Name: "payments", Address: "10.0.0.7:8443", TTLSeconds: 15,
})
_, err = client.Heartbeat(ctx, me.ID)
instance, err := client.Lookup(ctx, "payments", "jnb", "customer-17")
if atlas.IsCode(err, "no_healthy_instance") { /* fall back */ }

err = client.WatchWithOptions(ctx, atlas.WatchOptions{Kinds: []string{"service"}, Reconnect: true},
	func(e atlas.Event) error { log.Println(e.Type, e.Service.Address); return nil })
```

`List` follows every page; `ListPage` returns one. `Update`, `Replace`,
`Drain`, `Undrain`, `Delete`, `History`, `RecentHistory`, `LookupWithOptions`
(routing overrides), `Node`, `Members`, `Credentials`, `Backup` and `EvictNode`
cover the rest of the API, and `*atlas.APIError` carries the server's `Code`,
`RequestID` and `OwnerNode`.

### Node.js / TypeScript client

[`clients/node`](clients/node) is written in TypeScript and has no runtime
dependencies: it uses the `fetch` built into Node.js 20+. It covers the whole
API, including history, routing overrides and a watch stream that resumes
after disconnects.

```bash
cd clients/node && npm ci && npm run build
```

```ts
import { hostname } from "node:os";
import { AtlasClient, AtlasError } from "@manziosee/atlas-client";

const atlas = new AtlasClient("https://atlas.example:8080", process.env.ATLAS_TOKEN!);
const me = await atlas.register({ name: "payments", address: "10.0.0.7:8443", ttl_seconds: 15 },
  { idempotencyKey: `payments-${hostname()}` });
setInterval(() => atlas.heartbeat(me.id).catch(console.error), 5_000);

const instance = await atlas.lookup("payments", { region: "eu", stale: "exclude" });
try {
  await atlas.update(me.id, { version: "2.0.0" }, me.revision);
} catch (error) {
  if (error instanceof AtlasError && error.code === "precondition_failed") { /* re-read and retry */ }
}
for await (const event of atlas.watch({ kinds: ["service"], service: "payments" })) {
  console.log(event.type, event.service?.address);
}
```

To trust a private CA, set `NODE_EXTRA_CA_CERTS`, or pass your own `fetch` in
the client options.

### Java client

[`clients/java`](clients/java) targets Java 17+, uses `java.net.http` and has
no runtime dependencies; it includes a small JSON reader and writer.

```bash
cd clients/java && mvn -B install
```

```java
AtlasClient atlas = new AtlasClient("https://atlas.example:8080", System.getenv("ATLAS_TOKEN"));
Service me = atlas.register(new ServiceSpec("payments", "10.0.0.7:8443").ttlSeconds(15),
    null, "payments-" + InetAddress.getLocalHost().getHostName());
atlas.heartbeat(me.id());

Service instance = atlas.lookup("payments", new LookupOptions().region("eu").stale("exclude"));
try {
  atlas.update(me.id(), new ServicePatch().version("2.0.0"), me.revision());
} catch (AtlasException e) {
  if (e.code().equals("precondition_failed")) { /* re-read and retry */ }
}
atlas.watch("service", "payments", null, true, event -> {
  System.out.println(event.type() + " " + event.service().address());
  return true; // false stops watching
});
```

For a private CA or mutual TLS, pass an `HttpClient` built with your
`SSLContext`.

### C# / .NET client

[`clients/csharp`](clients/csharp) targets .NET 8 and uses only `HttpClient`
and `System.Text.Json`. Every call is async and takes a `CancellationToken`,
and the event stream is an `IAsyncEnumerable<AtlasEvent>` that reconnects and
resumes on its own. An optional package registers the client with
`IHttpClientFactory` (`services.AddAtlasClient(...)`).

```csharp
using var atlas = new AtlasClient("https://atlas.example:8080", Environment.GetEnvironmentVariable("ATLAS_TOKEN")!);
var me = await atlas.RegisterAsync(new ServiceSpec("payments", "10.0.0.7:8443") { TtlSeconds = 15 },
    idempotencyKey: "payments-" + Environment.MachineName);
await atlas.HeartbeatAsync(me.Id);

var instance = await atlas.LookupAsync("payments", new LookupOptions { Region = "eu", Stale = "exclude" });
await foreach (var change in atlas.WatchAsync(new WatchOptions { Kinds = "service", Service = "payments" }, ct))
{
    Console.WriteLine($"{change.Type} {change.Service?.Address}");
}
```

For a private CA or mutual TLS, pass a `SocketsHttpHandler` configured with your
certificates. See [`clients/csharp/README.md`](clients/csharp/README.md).

### Runnable Go, Python and C# services

[`examples/go`](examples/go), [`examples/python`](examples/python) and
[`examples/csharp`](examples/csharp) show a
service registering itself with a hostname-based idempotency key, refreshing
its 15-second TTL every five seconds, re-registering after an expired record,
and deregistering on shutdown. Each also includes a client command that looks
up the service through Atlas and calls the selected instance.

Start the three-node Compose cluster, then run one service in a terminal:

```bash
set -a
source .env
set +a
ATLAS_ADDR=http://127.0.0.1:8081 go run ./examples/go
```

In another terminal, with the same `ATLAS_TOKEN` and `ATLAS_ADDR`:

```bash
set -a
source .env
set +a
ATLAS_ADDR=http://127.0.0.1:8081 go run ./examples/go client
```

The Python example uses the same flow and its own port. Run the service in one
terminal and its client command in another:

```bash
set -a
source .env
set +a
ATLAS_ADDR=http://127.0.0.1:8081 python3 examples/python/service.py
```

```bash
set -a
source .env
set +a
python3 examples/python/service.py client
```

The C# example is an ASP.NET Core app built on the .NET client; it needs the
.NET 8 SDK:

```bash
ATLAS_ADDR=http://127.0.0.1:8081 dotnet run --project examples/csharp
ATLAS_ADDR=http://127.0.0.1:8081 dotnet run --project examples/csharp -- client
```

Press Ctrl-C to stop a service cleanly. The Go and Python examples need only
their standard libraries, and CI runs all three against a live Atlas node.

For a fully containerized run, the optional Compose profile gives the service
an address other containers can reach:

```bash
docker compose --profile examples up --build example-go
# In another terminal:
docker compose --profile examples exec example-go /usr/local/bin/example-go client
```

For Python, use `docker compose --profile examples up --build example-python`,
then run `docker compose --profile examples exec example-python python
/app/service.py client`. Stop the foreground `up` command with Ctrl-C to
deregister the service.

All four clients (Go, Python, Node.js, Java) run their tests against a freshly
started node in CI, using [`scripts/start-test-node.sh`](scripts/start-test-node.sh).

### Client-side load balancing

Services don't have to call `/v1/lookup` before every request. The Go client
keeps a live list of each service's routable instances: healthy (or
unknown-health when none is healthy), never draining, and from your region
first. It updates the list from the event stream and re-reads it every 30
seconds.

**HTTP:** use `atlas.NewTransport` as the `http.Client` transport and address
services as `<name>.atlas`. Requests rotate across instances. If an instance
refuses the connection, it's skipped for 30 seconds and a replayable request
(GET, HEAD, OPTIONS, PUT, DELETE, or anything with an `Idempotency-Key`) is
retried once on another instance. Other hosts pass through unchanged.

```go
transport := atlas.NewTransport(client, nil, atlas.InstanceOptions{Region: "eu"})
defer transport.Close()
httpClient := &http.Client{Transport: transport}
resp, err := httpClient.Get("http://payments.atlas/v1/charges")
```

**gRPC:** register the resolver once, then dial `atlas:///<name>`, optionally
with `?region=` and repeated `&tag=` filters. The connection follows the
instance list and uses `round_robin` unless your service config picks another
policy.

```go
import "github.com/manziosee/atlas/pkg/atlas/grpcresolver"

grpcresolver.Register(client)
conn, err := grpc.NewClient("atlas:///payments?region=eu&tag=v2", grpc.WithTransportCredentials(creds))
```

For finer control, `client.WatchInstances` returns the same live list with
`Instances`, `Pick` and `OnChange`.

Generate command completion with `atlas-cli completion bash`, `zsh`, `fish`,
or `powershell`, then load the printed script in the matching shell.

**Without Docker:**

```bash
make build && make test
ATLAS_GOSSIP_KEY=$(./bin/atlas-cli keygen) ATLAS_API_TOKENS=$(./bin/atlas-cli tokengen) ./bin/atlas-node
```

**Membership scale benchmark:**

```bash
make bench-scale
```

The in-process simulator checks full-view convergence at 100, 500, and 1,000
nodes using the production membership handlers, bounded UDP gossip, and TCP
push-pull semantics over a lossless fake transport. Results include
`convergence-ms`; CI uploads each run.

One local run on Windows/amd64 with an Intel Core i5-8350U at 1.70 GHz
(2026-10-20):

| Nodes | Full-view convergence |
|-------|-----------------------|
| 100 | 1.99 s |
| 500 | 26.78 s |
| 1,000 | 75.22 s |

These are single-run in-process measurements over a lossless simulated
transport. They measure gossip scheduling and membership merge costs, not
socket framing, AEAD CPU, network latency, packet loss, or cross-region links.
The 1,000-node run reached approximately 1.2 GiB peak process memory on this
host.

## Terraform

The [Terraform provider](terraform-provider-atlas/) registers things that
can't register themselves, such as databases, appliances and external
endpoints. It also reads services, lookups and members as data:

```hcl
resource "atlas_service" "orders_db" {
  name         = "orders-db"
  address      = "10.0.4.20:5432"
  health_check = "tcp://10.0.4.20:5432"
}

data "atlas_services" "payments" {
  name   = "payments"
  health = "healthy"
}
```

## Atlas Console

The Atlas Console in [`atlas-console/`](atlas-console/) is the web UI: a
public landing page plus an operator console. It is a static Next.js site.
Your browser talks to your node directly, so no console server ever sees
your token. It replaces the dashboard nodes used to embed.

| Screen | What it shows or does | Scope |
|--------|-----------------------|-------|
| **Landing page** | What Atlas is, how it works, features, quick start, docs, security notes, and a live, read-only preview of the demo cluster | none |
| **Connect** | Node URL + API token, or the read-only demo. Explains missing, invalid, expired and under-scoped tokens, and CORS problems | — |
| **Overview** | Node count, alive, needing attention, service instances, health breakdown, per-region table, live activity, recent changes, connection status and last update | read |
| **Nodes** | Searchable table of ID, state (text, icon and colour), region, gossip and API address, incarnation, time in state and services owned | read (evict: admin) |
| **Services** | Search and filters by health, region and draining; detail drawer with health-check or TTL settings, timestamps, revision and paged change history | read |
| **Service actions** | Register, edit (with `If-Match`), drain/undrain, heartbeat, and deregister after typing the ID to confirm; API errors in plain language | write |
| **Activity** | Live membership and service events with filters, pause and clear, and reconnect/disconnected states; plus the recorded history across services | read |
| **Lookup tester** | Runs `/v1/lookup` with region, tags, key and routing overrides, shows the chosen instance and why each candidate was picked or skipped, with the equivalent `curl` and `dig` | read |
| **Node admin** | Credential list/create/revoke (tokens shown once), exportable 90-day local audit log, registry backup download, and evicting failed nodes | admin |
| **Cluster map** | Graph, world map and matrix of the probe latency every node measures to every peer (`/v1/topology?scope=cluster`) | read |
| **Integrations** | Kubernetes clusters and Docker hosts feeding this cluster, with setup for Helm, the controller, the Docker agent and Terraform | read |
| **Docs, API, Security** | The site also serves the documentation, an API reference built from `openapi.yaml`, the security policy, About, Terms and Contributing, all rendered from this repository at build time | none |

There are no user accounts. Atlas authorizes requests with bearer tokens
scoped `read`, `write` or `admin`, and the console adapts to whatever the
token allows. It finds out by reading, never by changing anything. Tokens stay
in page memory, or in this tab's session storage if you tick *Keep me
connected*. Admins can create and revoke runtime credentials in the console;
their secrets are shown once and only digests replicate between nodes.
Environment-configured credentials remain managed through
`ATLAS_API_CREDENTIALS` and `SIGHUP`.

**Run it locally**

```bash
cd atlas-console
npm ci
npm run dev          # http://localhost:3000; /demo-api proxies the public demo
npm test             # unit tests; set ATLAS_LIVE_URL and ATLAS_LIVE_TOKEN for live end-to-end tests
npm run build        # static site in atlas-console/out
```

**Connect your own node.** A browser page may only call another origin
that allows it, so tell the node about the console:

```bash
ATLAS_CORS_ORIGINS=https://your-console.netlify.app   # dev mode already allows any origin
ATLAS_CONSOLE_URL=https://your-console.netlify.app    # optional: / and /dashboard redirect here
```

A console served over HTTPS can reach `http://localhost` nodes, but browsers
block plain `http://` for other hosts, so enable TLS on remote nodes.

**Deploy to Netlify.** Import the repository in Netlify. The root
[`netlify.toml`](netlify.toml) builds `atlas-console/` and publishes `out/`.
It proxies `/demo-api/*` to the demo cluster and sets security headers, so
no settings are needed. Any static host works the same way. Serve `out/`, and
proxy `/demo-api/` to a demo node if you want the demo button. Alternatively,
set `NEXT_PUBLIC_ATLAS_DEMO_URL` to a node that allows your origin.

## Walkthrough: a service from registration to failover

This walkthrough uses the three-node Compose cluster from
[Quick start](#quick-start), where your `.env` token has full access. Node
APIs are on ports 8081, 8082 and 8083.

```bash
export ATLAS_TOKEN=$(grep -E '^ATLAS_TOKEN=' .env | cut -d= -f2-)
auth=(-H "Authorization: Bearer $ATLAS_TOKEN" -H "Content-Type: application/json")
```

**1. Watch the registry from node 2** (in a second terminal). Writes to any
node show up here as they replicate:

```bash
curl -sN "${auth[@]}" "http://127.0.0.1:8082/v1/events?kinds=service"
```

**2. Register a service on node 1** with a 15-second heartbeat TTL. Run the
command twice: the first call returns `201 Created`, and the retry returns
`200` with the same `id` and `revision: 1`, because the idempotency key
identifies the record:

```bash
curl -si "${auth[@]}" -H 'Idempotency-Key: payments-host-7' \
  -d '{"name":"payments","address":"10.0.0.7:8443","version":"2.3.1","tags":["primary"],"ttl_seconds":15}' \
  http://127.0.0.1:8081/v1/services
ID=<id from the response>
```

**3. Send a heartbeat.** The service turns `healthy`, and the watcher prints
`service.registered` followed by `service.health`:

```bash
curl -s "${auth[@]}" -X POST http://127.0.0.1:8081/v1/services/$ID/heartbeat
```

**4. Look it up from node 3.** Every node holds a replica, so any of them can
answer:

```bash
curl -s "${auth[@]}" "http://127.0.0.1:8083/v1/lookup/payments?tag=primary"
```

**5. Update it through any node.** The service is owned by node 1, but you
can send the change to node 2. Node 2 forwards it to node 1 and returns the
result, so the response still shows `"node_id":"atlas-1"`:

```bash
curl -s "${auth[@]}" -X PATCH -d '{"version":"2.4.0"}' http://127.0.0.1:8082/v1/services/$ID
```

`If-Match` guards against overwriting someone else's change. The first call
succeeds and moves the revision forward; repeating it with the old revision
fails, through any node:

```bash
curl -s "${auth[@]}" -X PATCH -H 'If-Match: "3"' -d '{"version":"2.5.0"}' http://127.0.0.1:8083/v1/services/$ID
curl -s "${auth[@]}" -X PATCH -H 'If-Match: "3"' -d '{"version":"2.6.0"}' http://127.0.0.1:8083/v1/services/$ID
# {"error":"service revision does not match If-Match","code":"precondition_failed",...}
```

**Drain it before a deploy.** Lookups skip it right away (the watcher prints
`service.updated`), while it stays registered and healthy:

```bash
docker compose exec atlas-1 atlas-cli drain $ID --token "$ATLAS_TOKEN"
curl -s "${auth[@]}" "http://127.0.0.1:8083/v1/lookup/payments"   # no_healthy_instance
docker compose exec atlas-1 atlas-cli undrain $ID --token "$ATLAS_TOKEN"
```

**6. Let the process "crash."** Stop sending heartbeats. About 15 seconds
later the watcher prints `service.health` (now `unhealthy`), and lookups stop
returning it. After 45 seconds it prints `service.deregistered`.

**7. Lose a whole node.** Register something on node 3, then stop that node:

```bash
curl -s "${auth[@]}" -d '{"id":"search-1","name":"search","address":"10.0.0.9:9200"}' http://127.0.0.1:8083/v1/services
docker compose stop atlas-3
```

Its services are still listed, because nothing has deleted them yet. Clean
them up in any of these ways:
- Wait `ATLAS_ORPHAN_SERVICE_REAP` (10 minutes); the cluster deletes them.
- Delete one from any live node: `curl -X DELETE ... :8081/v1/services/search-1`.
- Evict the node and everything it owned:
  `docker compose exec atlas-1 atlas-cli evict atlas-3 --token "$ATLAS_TOKEN"`.

When the node returns (`docker compose start atlas-3`), it rejoins through
gossip. If its services were already deleted, registering `search-1` again
from any node creates a fresh record with that ID.

The same flow works from the [Python](#python-client) and Go clients, which
handle idempotency keys, `If-Match`, paging and event resumption for you.

## Configuration

All settings are environment variables with the `ATLAS_` prefix. The
annotated reference is **[.env.example](.env.example)**. The most important
ones:

The node can also load a `KEY=value` file selected by `ATLAS_CONFIG_FILE`.
Non-empty environment values override file entries. Keep this file private
when it contains gossip keys or API tokens. TLS certificates already reload
automatically. Send `SIGHUP` to reload gossip keys, API tokens, node admission,
rate limits, trusted proxies, and log level. Listener, node identity, database,
TLS mode, and timing changes require a restart.

| Variable | Default | Description |
|----------|---------|-------------|
| `ATLAS_ENV` | `development` | `production` enforces TLS. |
| `ATLAS_DEV` | `auto` | Dev mode generates the gossip key and an API token into `dev-credentials.json` next to the database, enables DNS on `:5353`, and prints a start banner. `auto` enables it only in development with no key, credentials or seeds configured; `true` forces it (refused in production); `false` disables it. |
| `ATLAS_NODE_ID` | hostname | Unique node name. |
| `ATLAS_REGION` | `local` / `FLY_REGION` | Used for region-aware routing. |
| `ATLAS_SEEDS` | — | `host:port` list; DNS names may resolve to many nodes. |
| `ATLAS_ALLOWED_NODE_IDS` | empty | Optional comma-separated node-ID admission allowlist; each node must list itself. |
| `ATLAS_GOSSIP_KEY` 🔒 | **required** | base64 256-bit key (`atlas-cli keygen`). |
| `ATLAS_GOSSIP_KEYS_SECONDARY` 🔒 | — | Decrypt-only keys for rotation. |
| `ATLAS_API_TOKENS` 🔒 | one credential option | Comma-separated legacy tokens, ≥ 32 chars; grant full API access without expiry. |
| `ATLAS_API_CREDENTIALS` 🔒 | one credential option | JSON array of `{token, scopes, expires_at}`; scopes are `read`, `write`, `admin`; expiry is required RFC3339. |
| `ATLAS_TLS_ENABLED` | `false` | HTTPS for the API (TLS 1.3). |
| `ATLAS_GRPC_ADDR` | `0.0.0.0:8082` | gRPC listener using the same TLS and bearer-token settings. |
| `ATLAS_PPROF_ADDR` | `127.0.0.1:6060` | Local-only Go pprof listener; configuration rejects non-loopback bind addresses. |
| `ATLAS_XDS_ADDR` / `ATLAS_XDS_CLUSTER` | off / `atlas_xds` | Serve Envoy REST xDS (CDS and EDS) on this address; see [Envoy (xDS)](#envoy-xds). Production requires a loopback bind unless client certificates are required. |
| `ATLAS_CORS_ORIGINS` | empty (`*` in dev mode) | Browser origins allowed to call the API, such as the Atlas Console's URL: comma-separated `https://host[:port]`, or `*` for any. Tokens are still required and no cookies are used. |
| `ATLAS_LOCATION` | empty | `latitude,longitude` for the console's cluster map. Unset, the map places the node by its region code (Fly.io, AWS, GCP, Azure). |
| `ATLAS_CONSOLE_URL` | empty | Where the Atlas Console is hosted. `/` and `/dashboard` redirect there, and the dev-mode banner prints a one-click connect link. |
| `ATLAS_TRUSTED_PROXIES` | empty | Comma-separated CIDRs allowed to supply `X-Forwarded-For` client addresses. Add the cluster's own network so forwarded writes are rate-limited per original client rather than per forwarding node. |
| `ATLAS_API_ADVERTISE_ADDR` | derived | Base URL peers use to forward writes here, for example `https://atlas-2.internal:8080`. Unset, it's the gossip advertise host with the `ATLAS_HTTP_ADDR` port. With TLS, peers verify this name against the node certificate, which must also allow client authentication. |
| `ATLAS_DB_PATH` | `data/atlas.db` | Per-node SQLite file for service registry persistence. |
| `ATLAS_HEALTH_CHECK_INTERVAL` / `_TIMEOUT` | `5s` / `1s` | Default probe interval (a service can set `check_interval_seconds`) and the deadline for each probe. Up to 16 probes run at once. |
| `ATLAS_ORPHAN_SERVICE_REAP` | `10m` | Delete services whose owning node has been gone this long; `0` disables. Minimum `1m`, so a restarting node keeps its services. |
| `ATLAS_ROUTING_STALE_POLICY` | `prefer-live` | How lookups and DNS treat instances whose owning node isn't alive: `include`, `prefer-live` or `exclude`. |
| `ATLAS_ROUTING_LATENCY` / `_TOLERANCE` | `nearest` / `5ms` | Prefer the nearest measured nodes (`nearest`) or ignore latency (`off`); the tolerance makes nodes this close to the nearest count as equal. |
| `ATLAS_HISTORY_RETENTION` | `168h` | How long service change history is kept; `0` turns history off. |
| `ATLAS_ANALYTICS_ENABLED` | `false` | Accept anonymous usage events from a hosted console at `POST /v1/telemetry/event`. Visitor IDs are stored only as day-scoped hashes; data is capped per day and kept 90 days. |
| `ATLAS_TELEMETRY_KEY` 🔒 | — | Shared key (32+ characters) that telemetry events must carry. Without it, anyone can submit events and countries are ignored. |
| `ATLAS_TLS_CLIENT_AUTH` | `false` | Require client certificates (mTLS). |
| `ATLAS_PROBE_INTERVAL` / `_TIMEOUT` | `1s` / `500ms` | Failure-detector timing. |
| `ATLAS_SUSPICION_TIMEOUT` | `5s` | Time a suspect has to refute. |
| `ATLAS_GOSSIP_INTERVAL` / `_FANOUT` | `200ms` / `3` | Dissemination speed. |

**Rotating the gossip key without downtime:**

1. Add the new key to `ATLAS_GOSSIP_KEYS_SECONDARY` on all nodes and signal
   each node with `SIGHUP` (or roll them).
2. Swap: set the new key as `ATLAS_GOSSIP_KEY` and the old one as secondary,
   then signal all nodes again.
3. Remove the old key and signal all nodes a final time.

## Deploy

### Kubernetes

The quickest path is the Helm chart, which can also register your annotated
Services in Atlas. See [docs/KUBERNETES.md](docs/KUBERNETES.md).

```bash
helm install atlas oci://ghcr.io/manziosee/charts/atlas -n atlas --create-namespace   --set k8sSync.enabled=true
kubectl annotate service payments atlas.io/register=true atlas.io/health=/healthz
```

Or apply the Kustomize overlays directly:

```bash
cp deploy/k8s/overlays/dev/secrets.env.example deploy/k8s/overlays/dev/secrets.env
# fill it with: atlas-cli keygen / atlas-cli tokengen
docker build -t atlas:dev .
kubectl apply -k deploy/k8s/overlays/dev
kubectl -n atlas get pods -w
kubectl -n atlas exec atlas-0 -- atlas-cli members --token "$TOKEN"
```

The `production` overlay adds cert-manager TLS, 5 replicas, a pinned image
and HTTPS probes. It needs cert-manager and a `ClusterIssuer` named
`atlas-ca-issuer`.

The Helm chart can optionally scale the StatefulSet on CPU and run scheduled
off-cluster snapshots plus a weekly restore check. Autoscaling requires the
cluster metrics API; it keeps at least three Atlas members. Backup jobs need
an S3 bucket and workload identity or an existing Secret with object-store
credentials. See the chart's [backup and scaling guide](deploy/helm/atlas/README.md).

The `atlas` ClusterIP service exposes Atlas DNS on port 5353 over UDP and TCP.
It serves registry records under `atlas.`; clients can query it directly or
configure a private CoreDNS forward rule. The NetworkPolicy limits DNS access
to the Atlas namespace and namespaces labeled `atlas.io/api-access: "true"`.
This publishes Atlas registrations to Kubernetes clients; it does not import
Kubernetes Services into Atlas.

Clusters using Prometheus Operator can install the optional scrape and alert
resources after its CRDs are available:

```bash
kubectl apply -k deploy/k8s/monitoring
```

**SQLite snapshots:** `atlas-cli db-backup -output ./atlas-backup.db` creates a
consistent snapshot while the node is running. Restore to a new path with
`atlas-cli db-restore -input ./atlas-backup.db -db ./atlas-restored.db`. The
restore command checks SQLite integrity and refuses to overwrite an existing
file. Stop the node before replacing its active database, and move the live
database plus any `-wal`/`-shm` files aside before restoring to the original
path.

### Fly.io (multi-region)

The root `fly.toml` runs the [live demo](#live-demo): two Machines in `cdg`,
each with its own `atlas_data` volume. A node refuses to start without a
gossip key and at least one API credential, and Fly will not create volumes
for an existing app. So set the secrets and create one volume per Machine
before the first deploy:

```bash
fly secrets set -a atlas-edge ATLAS_GOSSIP_KEY="$(atlas-cli keygen)" \
  ATLAS_API_CREDENTIALS='[{"token":"<admin token>","scopes":["admin"],"expires_at":"2027-10-23T00:00:00Z"}]'
fly volumes create atlas_data -a atlas-edge --region cdg --size 1 --count 2
fly deploy --build-arg VERSION="$(git describe --tags --always)" --build-arg COMMIT="$(git rev-parse HEAD)"
```

Writes that reach the wrong Machine are forwarded to the owner over Fly's
private network (each node advertises `http://[<private IP>]:8080`). Node
IDs default to the hostname, which on Fly is the Machine ID, so if forwarding
is unavailable a node falls back to answering with a `Fly-Replay` header.
Either way, clients behind the public load balancer never see `not_owner`.
Successful CI runs on `main` deploy through `.github/workflows/fly-deploy.yml`
(it can also be started by hand). When the `FLY_STAGING_API_TOKEN` secret
exists, the workflow first deploys the same revision to the isolated public
`atlas-staging.fly.dev` environment and smoke-tests it, and only then deploys
production; without it, production is deployed directly. `FLY_API_TOKEN` can
live in the repository or the `production` GitHub environment; add required
reviewers to that environment to gate production. To turn staging on,
provision the staging app, persistent volume and unique secrets once:

```bash
fly apps create atlas-staging
fly volumes create atlas_staging_data -a atlas-staging --region cdg --size 1
fly secrets set -a atlas-staging ATLAS_GOSSIP_KEY="$(atlas-cli keygen)" \
  ATLAS_API_TOKENS="$(atlas-cli tokengen)"
```

Staging is a separate one-node cluster with its own database and credentials;
do not reuse production keys or data. Add the `FLY_STAGING_API_TOKEN` secret
only after the app exists, since its presence switches staging on.

The multi-region example below uses `deploy/fly/fly.toml` instead:

```bash
fly apps create atlas-edge
fly secrets set -a atlas-edge ATLAS_GOSSIP_KEY="$(atlas-cli keygen)" ATLAS_API_TOKENS="$(atlas-cli tokengen)"
# Create one same-named, region-local volume for every Machine before deploy.
fly volumes create atlas_data --region jnb --size 1
fly volumes create atlas_data --region fra --size 1
fly volumes create atlas_data --region sin --size 1
fly volumes create atlas_data --region iad --size 1
fly deploy --config deploy/fly/fly.toml --dockerfile Dockerfile
fly scale count 4 --region jnb,fra,sin,iad -a atlas-edge
```

Nodes discover each other through `atlas-edge.internal` DNS over Fly's
private WireGuard network. Gossip is never exposed to the internet.
Each Machine mounts its own `/data` volume; Atlas replicates registry records
between nodes. Volumes are local to a Machine and do not replicate by
themselves. Create additional `atlas_data` volumes in a region before scaling
that region beyond one Machine, and keep independent database backups.

## Observability

- **Metrics** (`:9090/metrics`): members by state, Lifeguard local health score,
  probe RTT histogram and
  per-peer EWMA RTT gauges, probe
  timeouts, state transitions, refutations, packets and bytes, rejected
  packets by reason (`decrypt`, `decode`, `clock_skew`, `backpressure`, `admission`, `oversize`),
  HTTP requests and latency, DNS query counts by type/response code, malformed
  DNS messages, Go runtime.
- **Alerts** ([deploy/prometheus/alerts.yml](deploy/prometheus/alerts.yml)):
  node down, dead members, membership disagreement, a high probe-timeout
  rate, **forged gossip packets**, replay/clock skew, API auth failures.
- **Dashboard:** "Atlas — Cluster Overview" is provisioned in Grafana
  automatically.
- **Logs:** JSON via `slog`, with `X-Request-Id` on every API response.
- **Audit trail:** HTTP and gRPC access logs include operation, result,
  source address, and a non-secret token fingerprint; bearer values are never logged.

## Project layout

```
atlas/
├── api/v1/                 # OpenAPI spec, gossip + gRPC protos, generated typed gRPC SDK
├── clients/python/         # Python client (sync + asyncio) and its live-node tests
├── clients/node/           # TypeScript client for Node.js 20+, no runtime dependencies
├── clients/java/           # Java 17+ client on java.net.http, no runtime dependencies
├── clients/csharp/         # .NET 8 client on HttpClient, plus optional DI integration
├── examples/               # runnable Go, Python and C# services registered with Atlas
├── pkg/atlas/              # public Go HTTP client
├── cmd/
│   ├── atlas-node/         # the node daemon, TTL expiry and orphan reaper loops
│   ├── atlas-cli/          # operator CLI (members, services, watch, evict, backup, ...)
│   ├── atlas-agent/        # Docker-label agent: registers labeled containers
│   └── atlas-k8s/          # Kubernetes controller: registers annotated Services
├── internal/
│   ├── api/                # HTTP + gRPC handlers, admin routes, middleware chain
│   ├── events/             # event broker: IDs, backlog, Last-Event-ID resume
│   ├── httperr/            # JSON error bodies with stable codes
│   ├── config/             # env config, fail-closed validation, dev mode
│   ├── dockeragent/        # Docker Engine API client and container lifecycle sync
│   ├── k8ssync/            # Kubernetes list/watch client and Service → Atlas reconciler
│   ├── membership/         # SWIM failure detector + state machine
│   ├── transport/          # encrypted UDP
│   ├── security/           # keyring, TLS/mTLS, auth, rate limit, headers
│   ├── metrics/            # Prometheus collectors
│   ├── logging/ version/
│   ├── gossip/             # Phase 2: app-state broadcast, CRDTs
│   ├── routing/            # healthy-instance selection, region affinity, consistent hashing
│   └── storage/            # Phase 3: SQLite registry
├── atlas-console/          # Next.js web console and docs site, deploys to Netlify
├── terraform-provider-atlas/ # Terraform provider (separate Go module)
├── deploy/
│   ├── k8s/                # Kustomize base + dev/production overlays
│   ├── fly/                # Fly.io multi-region config
│   ├── docker-agent/       # Compose example: node + Docker-label agent
│   ├── helm/atlas/         # Helm chart (cluster + optional Kubernetes controller)
│   ├── prometheus/         # scrape config + alert rules
│   ├── grafana/            # provisioned datasource + dashboard
│   └── certs/              # generated local certs (git-ignored)
├── docs/                   # architecture, ADRs, assets
├── scripts/                # gen-secrets, gen-certs, chaos
├── .github/                # CI, CodeQL, Scorecard, release, Dependabot
├── Dockerfile  compose.yaml  Makefile  .env.example
└── SECURITY.md  CONTRIBUTING.md  LICENSE
```

## Roadmap

- [x] **Infra & security foundation:** encrypted transport, hardened API,
  CI/CD, containers, K8s, Fly.io
- [x] **Phase 1, membership:** join, probe, suspect, refute, dead, leave
- [x] **Phase 2, indirect probes:** direct checks fall back to up to three
  helper nodes, which relay acknowledgments.
- [x] **Phase 2, bounded dissemination:** member changes use a bounded queue
  with cluster-sized retransmission limits.
- [x] **Phase 2, Lifeguard local health:** repeated missed probes extend the
  local probe deadline up to 9x the configured timeout; successful probes
  reduce the score.
- [x] **Phase 2, TCP push-pull:** authenticated length-prefixed full membership
  snapshots over TCP every tenth gossip round; UDP updates remain MTU-bounded.
- [x] **Phase 2 follow-up:** versioned protobuf wire format for gossip and TCP
  push-pull, with a legacy JSON receive path during upgrades (`api/v1/gossip.proto`).
- [x] **Phase 3, service registry foundation:** HTTP and gRPC register/list/get/delete,
  SQLite persistence, owner health checks, gossip replication, CLI lookup, SSE events,
  and snapshot backup/restore.
- [x] **Phase 3 follow-up:** typed generated protobuf SDK: `atlas.registry.v1.RegistryService`
  with generated Go stubs in `api/v1`, field-masked updates, paging and a streaming `Watch`.
- [x] **Phase 3 follow-up, service lifecycle:** TTL heartbeats, deletion and automatic reaping
  of services whose owner left the cluster, idempotent registration, `PUT`/`PATCH` with
  `If-Match` revisions, owner-adopted IDs, and Fly.io replay of owner-only writes.
- [x] **Writes through any node:** nodes gossip their API address and forward updates,
  heartbeats and deletes to the owner with the caller's credential, over HTTP and gRPC.
- [x] **Client-side load balancing:** a Go `http.RoundTripper` for `<service>.atlas` hosts
  and a gRPC `atlas:///` resolver that follow live instance lists, skip draining
  instances and retry refused connections elsewhere.
- [x] **Steadier health checks:** HTTP, TCP and gRPC-health probes, per-service intervals,
  consecutive failure/success thresholds, and a draining flag for zero-downtime deploys.
- [x] **Phase 3 follow-up:** bounded registry digest repair over authenticated
  TCP push-pull, including tombstones and full snapshots capped at 100,000 rows.
- [x] **Adoption:** optional private-network DNS listener for healthy service
  A/AAAA and SRV records, with region-specific names, rotating answer sets,
  query metrics, and short configurable TTLs.
- [x] **Adoption:** standard-library-only Python client (`clients/python`) covering the
  whole API: registry CRUD, heartbeats, paging, resumable watch streams, admin calls,
  structured error codes, and an asyncio client, tested against a live node in CI.
- [x] **Kubernetes integration:** Kustomize deploys expose Atlas DNS to opted-in
  namespaces; the `atlas-k8s` controller imports annotated Services.
- [x] **Adoption follow-up:** Node.js/TypeScript and Java clients with no runtime
  dependencies, tested against a live node in CI; a service-history API
  (`/v1/services/{id}/history`, `/v1/history`, gRPC `GetServiceHistory`); and
  configurable stale-record and latency-routing policies, per node and per lookup.
- [x] **Adoption follow-up:** a C# / .NET 8 client (`clients/csharp`) on
  `HttpClient` and `System.Text.Json`, with async calls, an `IAsyncEnumerable`
  event stream that resumes after drops, admin operations, optional
  `IHttpClientFactory` registration and a runnable ASP.NET Core example, tested
  against a live node in CI.
- [x] **Adoption follow-up:** zero-setup dev mode (`docker run` prints a token
  and dashboard link), an `:edge` image from `main`, and `atlas-agent`, which
  registers Docker containers from `atlas.*` labels with health, draining and
  reconciliation.
- [x] **Runnable examples:** Go and Python services register with hostname-based
  idempotency keys, heartbeat TTLs, recover expired registrations, deregister on
  shutdown, and include clients that look up and call an instance
  (`examples/go`, `examples/python`); both run against a live node in CI.
- [x] **Phase 4, health-aware routing:** healthy instances, region affinity,
  per-peer EWMA probe latency, nearest measured instance, weighted rendezvous
  hashing, and weighted round-robin fallback.
- [x] **Weighted canary routing:** per-instance relative traffic weights flow
  through the API, gossip, Go/Python/Node.js/Java clients and Console form;
  unhealthy instances are automatically removed from selection.
- [x] **Service metadata:** key/value labels on every instance, replicated
  through gossip within a fixed size budget, filterable in listings and lookups
  (`meta=key:value`), editable in the console and supported by every client.
- [x] **Webhooks:** signed (HMAC-SHA256) event deliveries to HTTP endpoints,
  filtered by kind and service, retried with backoff in per-webhook order,
  with SSRF protections, delivery counters, a test endpoint, console
  management and `VerifyWebhook` in the Go client.
- [x] **Envoy integration:** nodes serve REST xDS v3 (CDS and EDS), mapping
  regions, traffic weights, health, draining, dead owners and metadata onto
  Envoy localities, weights, health statuses and subset metadata; verified
  against Envoy 1.32.
- [x] **Phase 5, dashboard foundation:** an authenticated, resumable stream of
  membership and registry events.
- [x] **Phase 5, Atlas Console:** a separate Next.js app (`atlas-console/`) that
  replaces the embedded dashboard: landing page with a live demo preview,
  cluster overview, nodes, services with detail and change history, live
  activity, a lookup tester that explains its choice, scoped service actions
  (register, edit, drain, heartbeat, deregister) and admin tools (credentials,
  backup, eviction). Nodes gain `ATLAS_CORS_ORIGINS` and `ATLAS_CONSOLE_URL`.
- [x] **Phase 5 follow-up:** cluster graph, geographic visualization and
  latency map: `/v1/topology` gathers every node's measured peer latency, and
  the console shows it as a graph, a world map (by region code or
  `ATLAS_LOCATION`) and a matrix.
- [x] **Kubernetes:** a Helm chart (published to GHCR as an OCI artifact) and
  `atlas-k8s`, a controller that mirrors annotated Services into Atlas, one
  instance per ready pod, draining terminating pods. Tested end to end in
  kind in CI.
- [x] **Infrastructure as code:** a Terraform provider (`atlas_service`
  resource; `atlas_services`, `atlas_service`, `atlas_lookup`,
  `atlas_members`, `atlas_node` data sources), with acceptance tests against
  a live node.
- [x] **Docs on the web:** the console site renders the docs, the API
  reference, security, about, terms and contributing pages from this
  repository at build time.
- [x] **Security operations:** optional node-ID admission allowlist, trusted
  proxy handling, TLS certificate reload, and non-secret bearer fingerprints
  in access logs.
- [x] **Security follow-up:** scoped and expiring API credentials.
- [ ] **Security follow-up:** cryptographic per-node identity, Vault integration,
  and signed update commits.
- [x] **API and SDK:** OpenAPI description, HTTP/gRPC registry endpoints,
  command-line lookup/watch, JSON output, configuration file, and public Go
  HTTP client.
- [x] **API follow-up:** generated typed protobuf SDK and admin operations
  (credential listing, streamed backups, failed-node eviction), keyset pagination with
  tag/version/node filters, and stable JSON error codes on every response.
- [x] **Test foundation:** protocol, SQLite, HTTP/gRPC, routing, proxy, fuzz,
  and failure-detection tests run in CI.
- [x] **Test scale coverage:** 100, 500, and 1,000-node in-process convergence
  benchmark runs in CI with artifact output; Compose chaos recovery also runs in CI.
- [x] **Test follow-up:** Compose chaos CI now tests process failure and
  recovery plus a running-node network partition and reconnection.
- [x] **Test follow-up:** authenticated k6 API load profile runs in Compose CI.
- [x] **TLS rotation end-to-end test:** an mTLS watch remains open during
  rotation, new connections receive the replacement certificate, and a client
  certificate from an unknown CA is rejected.
- [x] **Expanded Compose chaos:** 10% and 30% packet loss, 200 ms peer latency
  with routing preference changes, and a flapping link; CI reports detection
  and recovery durations. The optional `chaos-netem` sidecars alone receive
  `NET_ADMIN`, leaving Atlas nodes' default capabilities unchanged.
- [x] **Test coverage gate:** CI enforces 60% total statement coverage of
  hand-written code.
- [x] **Deployment foundation:** Compose, Kustomize dev/production overlays,
  Prometheus/Grafana, optional Prometheus Operator resources, and a Fly config.
- [x] **Deployment follow-up foundations:** Helm and IaC, CI-gated staging with
  manual production promotion, optional StatefulSet HPA, S3-compatible scheduled
  off-node backups and isolated restore drills.
- [ ] **Deployment environment activation:** provision Fly staging, configure
  GitHub deploy secrets/production approvals, and configure a backup bucket and
  workload identity. These require account-level access and are documented above.
- [x] **Documentation:** architecture, API spec, run instructions, console,
  backup/restore steps, and operator runbooks for API and membership alerts.
- [x] **Observability:** API availability and latency recording rules, SLO
  alerts, and Grafana panels for the rolling 5-minute objectives.
- [ ] **Repository operations:** release/tag creation, GitHub security settings,
  milestones, discussions, and hosted uptime page need repository access.
- [x] **Stretch:** consistent hashing is implemented in the routing package.
- [x] **Stretch follow-up:** deterministic revisioned LWW-register merge for
  replicated service records.
- [x] **Stretch follow-up:** public Fly.io demo: a two-node cluster in `cdg` with a
  read-only demo token, explorable from the console (see [Live demo](#live-demo)).
- [ ] **Stretch follow-up:** a multi-region global Fly.io demo.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). Architecture changes need an
[ADR](docs/adr/0000-template.md). Report security issues privately: see
[SECURITY.md](SECURITY.md).

Changes are listed in [CHANGELOG.md](CHANGELOG.md), and
[RELEASING.md](RELEASING.md) explains how releases and client packages are
published.

## License

[Apache 2.0](LICENSE)
