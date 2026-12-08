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

**Device:** Apple M4 Pro (12 cores, 24 GB RAM), macOS 26.7.3 (Darwin 25.6.0), go1.27.4, Node v26.14.0, Chromium 159.0.8154.6, Envoy 1.40.2. Run date 2026-12-08, 20 rounds of 10 s, seed 1796689968791810000, commit `68a1611`, webrpc v0.53.0. 0 errors, 0 retries. Nothing is pinned: servers, load generator and Chromium share all cores.

### Payload

Every call is `GetTimeline(req: TimelineRequest) => (tweets: []Tweet, nextCursor: string)`, from `schema/timeline.ridl` (also `schema/timeline.proto`).

A Tweet holds an id, text, language and timestamp. It also holds its author (a User with counts and a profile image URL), Metrics (retweets, replies, likes, quotes, impressions), Entities (hashtags, mentions, URLs), media URLs and an optional reply-to id.

One response carries 20 tweets. The size of the fixture is 13,891 B as JSON, 6,718 B as protobuf and 3,449 B as gzipped JSON.

### Browser max req/s (Chrome, closed loop)

Higher is better. Median of 20 rounds, with min-max in brackets.

| Contender | HTTP/1.1 | HTTP/2 + TLS |
|---|---:|---:|
| webrpc (json) | 2,021 (1,887-2,182) | 1,912 (1,784-2,026) |
| webrpc (json/v2) | 2,024 (1,861-2,153) | 1,938 (1,729-2,084) |
| webrpc (sonic) | 2,068 (1,899-2,209) | 1,972 (1,770-2,128) |
| REST (hand-written baseline) | 2,112 (1,897-2,232) | 2,020 (1,761-2,115) |
| grpc-gateway | 1,491 (1,396-1,637) | 1,479 (1,364-1,567) |
| gRPC-Web (Envoy) | 1,352 (1,290-1,471) | 1,396 (1,243-1,472) |
| Connect (json) | 1,546 (1,383-1,663) | 1,457 (1,389-1,558) |
| Connect (proto) | 1,850 (1,658-1,944) | 1,749 (1,552-1,848) |
| Connect (gRPC-Web) | 1,779 (1,705-1,914) | 1,695 (1,504-1,810) |
| Twirp (json) | 1,469 (1,388-1,551) | 1,413 (1,273-1,497) |
| Twirp (proto) | 1,660 (1,563-1,779) | 1,605 (1,484-1,688) |

### Go server cost and max

A Go load generator drives each server. Server CPU is µs per request, lower is better. Max req/s is the Go client's closed-loop maximum.

| Contender | HTTP/1.1 µs/req | HTTP/1.1 max req/s | HTTP/2 + TLS µs/req | HTTP/2 + TLS max req/s |
|---|---:|---:|---:|---:|
| webrpc (json) | 188 | 6,797 † | 213 | 6,791 † |
| webrpc (json/v2) | 189 | 6,802 † | 213 | 6,834 † |
| webrpc (sonic) | 163 | 9,747 | 187 | 9,323 |
| REST (hand-written baseline) | 183 | 6,803 † | 211 | 6,853 † |
| grpc-gateway | 576 | 2,888 | 552 | 3,164 |
| gRPC-Web (Envoy) | 260 | 6,557 | 149 | 7,927 † |
| Connect (json) | 291 | 4,316 † | 321 | 4,548 † |
| Connect (proto) | 152 | 9,563 † | 170 | 9,486 † |
| Connect (gRPC-Web) | 164 | 9,086 † | 205 | 9,040 |
| Twirp (json) | 377 | 3,413 † | 418 | 3,733 † |
| Twirp (proto) | 156 | 8,766 † | 174 | 8,914 † |

† Client-bound: load generator cores are at least server cores, so max req/s there partly measures the client. µs/req is unaffected. Unmarked rows are not client-bound.

### Go JSON codecs in webrpc

Request decode and response encode on webrpc's generated types, averaged over 5 runs of `make micro` (`BenchmarkServer*`).

| Step | [encoding/json](https://pkg.go.dev/encoding/json) | [json/v2](https://pkg.go.dev/encoding/json/v2) | [sonic](https://github.com/bytedance/sonic) |
|---|---|---|---|
| Request decode | 2.95 µs | 2.92 µs | 1.10 µs |
| Response encode | 23.1 µs | 21.7 µs | 20.7 µs |

The server spends about 188 µs of CPU per request with encoding/json, and about 163 µs with sonic. The codec is about 26 µs of that. The rest is HTTP, gzip and webrpc's handler, see [webrpc/webrpc#579](https://github.com/webrpc/webrpc/issues/579). Sonic wins mostly on decode. The response is string-heavy, where encoding/json is already fast.

### Browser encode and decode

One response in Chromium, no network, µs per call. Lower is better. `json` returns a plain object. The other codecs return typed messages, so decode is not like for like.

| Codec | Encode µs | Decode µs | Decode returns |
|---|---:|---:|---|
| google-protobuf binary (serializeBinary/deserializeBinary) | 310.0 | 88.3 | typed-message |
| json (JSON.stringify/parse) | 8.5 | 19.6 | plain-object |
| protobuf-es binary (toBinary/fromBinary) | 47.0 | 63.2 | typed-message |
| protobuf-es json (toJsonString/fromJsonString) | 61.2 | 144.3 | typed-message |
| protobuf-ts binary (toBinary/fromBinary, twirp-proto) | 334.0 | 68.3 | typed-message |
| protobuf-ts json (toJsonString / fromJson(JSON.parse), twirp-json) | 84.5 | 107.3 | typed-message |

### Client bundle size

Gzipped bytes. Client only is the contender's script. Shipped adds the bench page.

| Contender | Client only | Shipped |
|---|---:|---:|
| webrpc (json) | 2,029 | 4,251 |
| webrpc (json/v2) | 2,029 | 4,251 |
| webrpc (sonic) | 2,029 | 4,251 |
| REST (hand-written baseline) | 352 | 2,632 |
| grpc-gateway | 2,805 | 5,032 |
| gRPC-Web (Envoy) | 72,107 | 74,766 |
| Connect (json) | 35,032 | 37,252 |
| Connect (proto) | 35,024 | 37,259 |
| Connect (gRPC-Web) | 34,674 | 36,928 |
| Twirp (json) | 14,641 | 16,923 |
| Twirp (proto) | 14,636 | 16,928 |

### Latency: not published for this run

The browser rate rounds failed the 10 ms dispatch-lag gate in nearly every round. Median dispatch lag was about 20 ms for all contenders, and only 0 to 5 of 20 rounds were clean. That is a harness and timer artifact, not a difference between frameworks. The Go rate rounds for the heaviest JSON servers (grpc-gateway, Connect json, Twirp json) kept 0 of 20 rounds. Their server CPU slows the co-located load generator, so the gate would bias the chart. Latency follows after a harness fix.

Raw data and charts are in the run directory (`results/` is gitignored). Reproduce the run with `make bench ARGS="-rounds 20"`.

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
