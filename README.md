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
│   fetch()                           │ ◀───────── │ gzip (Accept-Encoding)       │
│   decode response                   │            └──────────────────────────────┘
│ latency = done − intended start     │
└─────────────────────────────────────┘
        gRPC-Web only:  Chromium ──▶ Envoy (/bench/ static, grpc_web, gzip) ──h2c──▶ Go gRPC server
```

Each framework runs its own generated or official client. Twirp has no JS/TS client of its own; its README lists community ones, and protobuf-ts has the most downloads of the maintained TypeScript options (twirp-ts has had no release since 2022):

| Contender | Browser client | Wire format |
|---|---|---|
| webrpc (json), (json/v2), (sonic) | webrpc-gen TypeScript client | JSON |
| REST | hand-written `fetch` | JSON |
| grpc-gateway | `openapi-fetch` + `openapi-typescript`, generated from `protoc-gen-openapiv2` | JSON |
| Connect (json / proto / gRPC-Web) | `@connectrpc/connect-web` | JSON / protobuf / gRPC-Web |
| Twirp (json / proto) | `@protobuf-ts/twirp-transport` 2.11.1 + `@protobuf-ts/plugin` 2.11.1 (protobuf-ts runtime) | JSON / protobuf |
| gRPC-Web | official `grpc-web` + google-protobuf, via Envoy | gRPC-Web |

grpc-gateway forwards to a gRPC backend over loopback inside the same process. Its numbers include that hop.

## What is measured

Two tracks run in one `make bench`. The browser track is the headline. The Go track explains it.

1. **Browser end to end (headline):** a call starts at its scheduled time and ends when the decoded response is in JS. It covers encode, network, server and decode. Chromium runs each contender's own client against the Go server. Reported per transport: max req/s, then p50 / p90 / p99 at one common rate.
2. **Browser codec:** encode and decode of one response in Chromium, without the network.
3. **Bundle size:** what each client adds to the page, gzipped. Reported two ways: shipped (bench page plus the contender's script) and client only.
4. **Server cost (Go track):** a Go load generator replaces the browser and pushes each server to its maximum. The headline number is **server CPU per request** in µs: CPU time of the server process (plus Envoy and the gRPC backend for gRPC-Web) over completed calls. It does not count the client. Max req/s from this track is also published, with loadgen cores next to server cores.
5. **Go codec micro:** `make micro` times the libraries on shared fixture types (`BenchmarkClient*`) and the request decode and response encode that each Go server really runs, on its generated types (`BenchmarkServer*`).

## Method

Each contender is a Go server plus a client that speaks HTTP + JSON or protobuf, driven the way a browser would.

- **Connections.** `http1` is cleartext HTTP/1.1 with at most 6 connections per host, like Chrome. In the Go track 64 calls stay in flight and the extra ones queue, as in a browser. `h2tls` is HTTP/2 over TLS 1.3 with one connection and concurrent streams. The Go loadgen flags an `h2tls` round that dialed more than one connection, and an `http1` round that had more connections open at once than the limit. `-conns` overrides the Go HTTP/1.1 limit and `-concurrency` the Go calls in flight. In Chromium the connection limits are the browser's own, and the browser track defaults to 6 calls in flight (`-browser-concurrency`), a realistic page.
- **Compression.** Every contender runs with HTTP gzip on, as a browser would get it. Each server runs the `-gzip` wrapper (Envoy runs a gzip compressor), and clients send `Accept-Encoding: gzip`. Connect and gRPC protocol-level compressors are off for everyone. Preflight asserts that each contender's response came back gzipped, in Go and, for the RPC itself, in Chromium (which also asserts HTTP/1.1 or h2 as intended, Envoy included). Size mode asks for identity explicitly, so it counts identity bytes and computes gzip bytes offline.
- **Server CPU per request** is process CPU time (user + system) of the server over completed calls, per round. The load generator samples it over the timed window only, after priming, and core counts divide by the real window length. The summary holds the median. A client-bound bar is hatched: the client may be the limit and the server not saturated. The browser rounds also record server CPU per request in `raw/`, but it includes validation, warmup and static files, so it is not charted.
- **Client-bound.** A max result is marked `client_bound` when loadgen cores are at least server cores. The client may then set the limit, and the bar is hatched.
- **Throughput.** Max mode is a closed loop. It stops the clock at the duration and counts only calls that completed before it.
- **Latency** is open loop. Each call is dispatched at its intended time and its latency counts from that time. One rate serves every contender and both transports: 50% of the lowest median max across all of them. The browser track and the Go track each have their own rate. Contenders differ in capacity, so every result also publishes `utilization`, the common rate over its own median max, and the latency charts print it ("38% of max").
- **Round checks.** A paced Go round is flagged when it reaches less than 97% of the target rate or its send lag p99 (actual minus intended start) exceeds the gate. A paced browser round is flagged at under 97% of the rate or a dispatch lag p99 over the gate. The browser stamps the tick inside the Worker, so dispatch lag is the schedule's own accuracy. Main-thread delay after the tick stays in the latency, which counts from the intended start. Gates: `-max-send-lag-ms` (default 5) and `-max-dispatch-lag-ms` (default 10), recorded in `meta.json`.
- **Flagged data is not a headline.** Flagged rounds are left out of the latency medians and the label shows how many were clean ("n=9/10"). A contender and transport pair with fewer than half its rounds clean is left out of the latency chart, and the chart subtitle names it. A chart with no bars says so and the run logs a warning. Every round stays in `raw/` and `summary.json` `results` keeps the flags.
- **Few rounds.** With fewer than 3 rounds `summary.json` has `preliminary: true` and every chart subtitle says "preliminary, n=<rounds>".
- **Errors and retries.** A failed request is counted. A round with more than 0.1% errors is retried once, and the run fails if it is still over. Every attempt stays in `raw/` (`attempt`, and `rejected` for a discarded one). `summary.json` counts `retries` per result, and a retried round is flagged, so it is not part of the latency medians.
- **Timeouts.** Go: `http.Client.Timeout` guards against stuck calls, and call contexts carry no deadline, so Connect and gRPC send no `Connect-Timeout-Ms` or `Grpc-Timeout`. Browser: every call has an `AbortController`.
- **Order.** Contender order is shuffled each round and transport order once per run, from `-seed` (default time-based, saved in `meta.json`). The browser and Go tracks use the same rounds, duration and shuffle.
- **Correctness.** Preflight deep-compares one decoded response per contender and transport against the fixture, in Go and in Chromium.
- **Browser isolation.** The page must be `crossOriginIsolated` (COOP, COEP and CORP headers) so `performance.now()` has full resolution. The runner fails otherwise.
- **Envoy.** gRPC-Web runs through Envoy, which also serves `/bench/` from its own origin (18080 for HTTP/1.1, 18443 for HTTP/2 + TLS). In the browser track the official `grpc-web` client drives it. In the Go track the **connect-go gRPC-Web client** drives it, so that row is not the official client. Unpinned, Envoy gets every core, like the Go servers. On Linux it is pinned to the same 2 CPUs as one Go server.
- **Spread.** A result whose min-max spread exceeds 15% of its median is flagged and marked in the charts (hatched bar and a plus-minus sign).
- **Preflight.** The runner fails fast if a port is busy, watches child processes, and treats a server as ready only after a real fixture call succeeds.
- **Raw data.** Everything a chart shows comes from files in the run directory, discarded attempts included: `raw/*.jsonl` per round, `raw/browser-*.jsonl`, `raw/browser-latencies-*.json`, `browser-codec.json`, `sizes.json`, `micro.txt` and `meta.json`.

### Disclosures

Each framework runs with its defaults on purpose.

- `Content-Length` is set only by Twirp, and only on identity responses: gzip drops it. webrpc does not set it yet, tracked in [webrpc/webrpc#579](https://github.com/webrpc/webrpc/issues/579).
- Twirp JSON uses proto field names and emits unpopulated fields.
- protojson quotes int64 values, and protobuf-go injects random whitespace into its JSON, so protojson byte counts vary slightly per build.
- Idle servers stay up while another transport or contender runs.
- On Linux the loadgen is pinned to two CPUs with `GOMAXPROCS=2`, the servers (and Envoy) to the other two. On macOS nothing is pinned and everything shares all cores, Chromium included, so Go throughput there is exploratory: use pinned Linux for rankings.
- webrpc's TypeScript client `JSON.parse`s the body and returns the plain object. The protobuf-es and google-protobuf clients return typed messages. Browser decode numbers are not like for like, and the codec chart says so.
- Bundle sizes include what a contender cannot drop: `connect-web` bundles both Connect codecs, and the protobuf-es clients keep the `google/api/annotations` descriptor.
- sonic is tuned for amd64. Compare it on x86_64 before drawing conclusions from arm64.

## Results

Pending the first full run on a dedicated machine. No numbers are published here until then.

A run writes `results/<run>/charts/index.html`. Read it top to bottom:

1. **Browser p50 / p99 latency.** Lower is better. Each bar says how much of that contender's own max the common rate is ("38% of max"). A contender at a higher share works harder at the same rate. Pairs with a flag are left out.
2. **Browser max req/s.** Higher is better. Hatched bars are flagged: spread above 15% or a retried round. The limit may be the browser tab, not the server.
3. **Server CPU per request.** Lower is better. This is the cost to the server alone, without the client.
4. **Go throughput.** Max req/s of the Go client against the server, with loadgen and server cores. Hatched when client-bound. The server CPU bar is hatched for the same reason.
5. **Go latency, response size, browser codec, bundle size.**

Every chart subtitle says "preliminary, n=<rounds>" for runs under 3 rounds. Do not quote those.

## Run

Prerequisites:

- Go (see `go.mod`), Node and pnpm
- Envoy on `PATH` (the run fails without it, unless you pass `-skip-grpc-web`)
- `make setup` once: `pnpm -C web install`, `pnpm -C web exec playwright install chromium` and `make certs`

`make bench` and `make bench-quick` rebuild `web/dist` first. The run checks the prerequisites before it starts any server, including that the Chromium binary is installed.

```
make bench-quick   # 1 round x 5 s, writes results/<run>/ and charts/index.html (about 14 minutes)
make bench         # builds web/dist, then 10 rounds x 10 s, browser and Go tracks (about 3.5 hours: 10 rounds x 88 runs of 10 s each plus Chromium startup)
make micro         # Go codec microbenchmarks; RUN=results/<run> saves them next to a run
```

Pass flags with `make bench ARGS="..."`. Flags of `cmd/bench` (`go run ./cmd/bench -h`): `-browser=false` skips the Chromium phase, `-skip-grpc-web`, `-max-send-lag-ms`, `-max-dispatch-lag-ms`, `-browser-tabs`, `-browser-concurrency` (default 6), `-conns`, `-concurrency`, `-contenders`, `-transports`, `-rounds`, `-duration`, `-seed`.

Output: `results/<UTC time>-<git sha>-<webrpc version>-<os>-<arch>/` with `meta.json` (machine, versions, Chromium), `summary.json` (medians, flags, charts), `raw/`, `logs/`, `charts/index.html`, `micro.txt`, `browser-codec.json` and `sizes.json`. `scripts/run.sh` runs the bench, saves `micro.txt` and renders the charts.
