# webrpc benchmarks

These benchmarks are web-first. They measure one thing: a web app calling its API from the browser. Service-to-service (server to server) calls are out of scope.

## Setup

Every framework serves the same timeline API from one Go server. The browser loads the bench page from that same origin, so there is no CORS preflight.

```
 Headless Chromium (Playwright)                      Go server, one per framework
┌─────────────────────────────────────┐            ┌──────────────────────────────┐
│ /bench/bench.html?client=<name>     │            │ static: /bench/ (same origin)│
│                                     │  HTTP/1.1  │                              │
│ Worker ── schedules each call ──┐   │  (≤6 conn) │ generated handler            │
│                                 ▼   │ ─────────▶ │   decode request             │
│ framework's TS client               │ HTTP/2+TLS │   build fixture response     │
│   encode request (JSON or proto)    │  (1 conn)  │   encode response            │
│   fetch()                           │ ◀───────── │ gzip if the client asks      │
│   decode response                   │            └──────────────────────────────┘
│ latency = done − intended start     │
└─────────────────────────────────────┘
        gRPC-Web only:  Chromium ──▶ Envoy (grpc_web filter) ──h2c──▶ Go gRPC server
```

Each framework runs its own generated or official client:

| Contender | Browser client | Wire format |
|---|---|---|
| webrpc (json), (json/v2), (sonic) | webrpc-gen TypeScript client | JSON |
| REST, grpc-gateway | hand-written `fetch` | JSON |
| Connect (json / proto / gRPC-Web) | `@connectrpc/connect-web` | JSON / protobuf / gRPC-Web |
| Twirp (json / proto) | Twirp client on protobuf-es | JSON / protobuf |
| gRPC-Web | official `grpc-web` + google-protobuf, via Envoy | gRPC-Web |

What each number means:

1. **Browser end to end:** a call starts at its scheduled time and ends when the decoded response is in JS. It covers encode, network, server and decode. The runner for this is not built yet, so no browser latency is published below.
2. **Browser codec:** encode and decode of one response in Chromium, without the network.
3. **Bundle size:** what each client adds to the page, minified and gzipped.
4. **Server cost:** a Go load generator replaces the browser to push each server to its maximum req/s. It shows how much traffic one server handles, not what a user feels.

## Results

Preliminary: a quick local run, 1 round × 5 s. The full run (10 rounds × 10 s on CI, x86_64 and arm64) and the headless-Chromium load test are not published yet.

**Device:** MacBook Pro, Apple M4 Pro (8 performance + 4 efficiency cores), 24 GB, macOS 26.7.3. Go 1.27.4, Chromium (Playwright), webrpc-gen v0.53.0. Nothing pinned: servers and loadgen share all cores.

**Payload:** one mid-sized timeline response, 13.9 KB JSON or 6.7 KB protobuf (3.4 KB gzipped either way).

### Throughput and latency (Go client)

Max requests per second at 64 concurrent calls. Latency is p50 / p99 at a fixed 2,485 req/s over HTTP/2 + TLS.

| Contender | HTTP/1.1 req/s | HTTP/2 + TLS req/s | p50 ms | p99 ms |
|---|---:|---:|---:|---:|
| webrpc (json) | 17,992 | 10,087 | 0.27 | 0.62 |
| webrpc (json/v2) | 17,952 | 9,920 | 0.28 | 0.72 |
| **webrpc (sonic)** | **45,780** | 18,220 | 0.23 | 0.50 |
| REST | 19,420 | 10,263 | 0.27 | 0.61 |
| grpc-gateway | 7,757 | 4,970 | 1.27 | 19.94 |
| gRPC-Web (Envoy) | 29,463 | **19,272** | 0.27 | 0.67 |
| Connect (json) | 12,566 | 9,581 | 0.44 | 1.34 |
| Connect (proto) | 37,061 | 19,186 | 0.19 | 0.44 |
| Connect (gRPC-Web) | 32,919 | 15,785 | 0.21 | 0.50 |
| Twirp (json) | 8,412 | 5,717 | 0.60 | 1.44 |
| Twirp (proto) | 26,156 | 14,454 | 0.19 | 0.44 |

- The Go client opens one HTTP/1.1 connection per concurrent call (64). Chrome opens at most 6 per host, so HTTP/1.1 numbers here are higher than a browser could reach.
- Over HTTP/2, both Chrome and this client use one connection per origin.
- HTTP/1.1 latency is left out: several rounds missed their send schedule on this unpinned Mac.

### Encode / decode, one response (µs, median)

| Contender | Go server: encode | Go server: decode | Browser: encode | Browser: decode |
|---|---:|---:|---:|---:|
| webrpc (json), REST | 19.8 | 45.0 | **5.4** | **12.9** |
| webrpc (json/v2) | 19.9 | 45.5 | **5.4** | **12.9** |
| webrpc (sonic) | 19.3 | 20.1 | **5.4** | **12.9** |
| Connect (proto), Twirp (proto) | **8.0** | **13.8** | 32.3 | 31.8 |
| gRPC-Web, Connect (gRPC-Web) | **8.0** | **13.8** | 186.5 ¹ | 56.3 ¹ |
| Connect (json) | 67.5 | 114.6 | 42.0 | 101.0 |
| Twirp (json) | 67.5 | 114.6 | 42.2 | 62.3 |
| grpc-gateway | 67.5 | 114.6 | 5.4 | 12.9 |

- Go server: `encoding/json` v1 and v2, sonic, protobuf-go and protojson.
- Browser: `JSON.stringify` / `JSON.parse` for webrpc, REST and grpc-gateway; protobuf-es for Connect and Twirp.
- ¹ The official gRPC-Web client uses google-protobuf. Connect (gRPC-Web) uses protobuf-es: 32.3 / 31.8.
- All three webrpc variants ship the same TypeScript client, so their browser numbers are one measurement.
- Browser numbers: Chromium, median of 7 randomized rounds, checksum-verified, full timer resolution.

### Browser client size

Client code only, without the shared page harness.

| Contender | Minified | Gzipped |
|---|---:|---:|
| REST, grpc-gateway (hand-written `fetch`) | 0.5 KB | 0.4 KB |
| **webrpc** (all three) | 6.9 KB | **2.0 KB** |
| Twirp (json / proto) | 105 KB | 29.0 KB |
| Connect (json / proto / gRPC-Web) | 131 KB | 36.3 KB |
| gRPC-Web | 507 KB | 72.1 KB |

## Method

Each contender is a Go server and a Go client that speak HTTP + JSON or protobuf, driven the way a browser would.

- **Transports.** `http1` is cleartext HTTP/1.1, one connection per concurrent call. `h2tls` is HTTP/2 over TLS 1.3, where all calls share one connection and run as concurrent streams, like a browser. The loadgen counts dials and flags an `h2tls` round that used more than one connection.
- **Concurrency.** `-concurrency` (alias `-conns`) is the same for every contender, default 64.
- **Throughput** is end to end: the Go client and the server share the box, so it measures both. Read `max_loadgen_cores` and `max_server_cores` in `summary.json` to see which side saturated. Loadgen and server process CPU time is recorded for every round.
- **Latency** is open loop. Each call is dispatched on its own at its intended time and its latency counts from that time. One rate serves every contender and both transports: 50% of the lowest median max RPS across all of them. The rate and concurrency are printed in every latency chart.
- **Round checks.** A paced round is flagged, not hidden, when it reaches less than 97% of the target rate or its send lag p99 (actual minus intended start) exceeds 1 ms. Achieved rate and send lag are in `raw/` and `summary.json`.
- **Max mode** stops the clock at the duration and counts only calls that completed before it.
- **Errors.** A failed request is counted. A round with more than 0.1% errors is retried once, and the run fails if it is still over.
- **Timeouts.** `http.Client.Timeout` guards against stuck calls. Call contexts carry no deadline, so Connect and gRPC send no `Connect-Timeout-Ms` or `Grpc-Timeout`.
- **Order.** Contender order is shuffled each round and transport order once per run, from `-seed` (default time-based, saved in `meta.json`).
- **Compression.** No contender compresses. `grpc-web` and `connect-grpcweb` use identical client options. Size mode fails if a response carries `Content-Encoding` or `Grpc-Encoding` (other than `identity`).
- **Size chart.** Bytes are identity response bodies. gzip is computed offline from the identity body. gRPC-Web includes the 5-byte frame header and the trailer frame. It is one deterministic measurement.
- **Spread.** A result whose min-max spread exceeds 15% of its median is flagged and marked in the charts (hatched bar and a plus-minus sign).
- **Preflight.** The runner fails fast if a port is busy, watches child processes, and treats a server as ready only after a real fixture call succeeds.
- **Run directory.** `results/<UTC time>-<git sha>-<webrpc version>-<os>-<arch>/`, printed by `cmd/bench` and passed to `cmd/charts` by `scripts/run.sh`.

### Disclosures

Each framework runs with its defaults on purpose.

- `Content-Length` is set only by Twirp. webrpc does not set it yet, tracked in [webrpc/webrpc#579](https://github.com/webrpc/webrpc/issues/579).
- Twirp JSON uses proto field names and emits unpopulated fields.
- protojson quotes int64 values, and protobuf-go injects random whitespace into its JSON, so protojson byte counts vary slightly per build.
- Idle servers stay up while another transport or contender runs.
- On Linux the loadgen is pinned to two CPUs with `GOMAXPROCS=2`, the servers (and Envoy) to the other two. On macOS nothing is pinned and everything shares all cores.

## Run

```
make bench-quick   # 1 round x 5 s, writes results/<run>/ and charts/index.html
make bench         # 10 rounds x 10 s
```
