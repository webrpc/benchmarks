# Plan: webrpc benchmarks

## Summary

A small, reproducible benchmark of the ways a web app calls a backend: webrpc, plain REST,
and the two common ways to put gRPC on the web. One service, one mid-sized payload, over
HTTP/1.1 and HTTP/2 + TLS. Results feed the Benchmarks section on webrpc.io.

Headline numbers come from a real browser (see "Browser scenario"). A Go loadgen measures server cost.

| Contender | Path |
|---|---|
| `webrpc-jsonv1` | JSON straight to a webrpc-gen `-target=golang -json=stdlib` server (`encoding/json`) |
| `webrpc-jsonv2` | same, `-json=v2` (`encoding/json/v2`) |
| `webrpc-sonic` | same, `-json=sonic` |
| `rest` | JSON straight to a hand-written `net/http` handler + `encoding/json`: what teams write without codegen |
| `grpc-gateway` | REST/JSON → grpc-gateway → gRPC. Gateway runs in the same process and dials the gRPC server over loopback (the documented default) |
| `grpc-web` | gRPC-Web → Envoy `grpc_web` filter → gRPC over h2c. Loadgen speaks gRPC-Web with the connect-go client library (client only) |
| `connect-json` | Connect protocol, JSON (`protojson`), straight to a connect-go server |
| `connect-proto` | Connect protocol, protobuf binary, same server |
| `connect-grpcweb` | gRPC-Web answered natively by the same connect-go server, no Envoy |
| `twirp-json` | Twirp, JSON (`protojson`), straight to a Twirp server |
| `twirp-proto` | Twirp, protobuf binary, same server |

Transports, browser-facing side: HTTP/1.1 and HTTP/2 + TLS. 11 contenders × 2 transports = 22 pairs.

Metrics:
1. Encode/decode cost per library (`go test -bench`).
2. Max throughput (requests/s at saturation).
3. Latency p50 / p90 / p99 at a fixed request rate.
4. Bytes on the wire, gzip off and on.
5. Streaming msgs/s and time to first message (follow-up PR).

We publish every result, including where webrpc loses.

## Browser scenario (primary)

webrpc is web-first, so the headline numbers come from a real browser, not the Go loadgen.
The Go loadgen numbers stay, relabeled "server cost".

- Browser: headless Chromium via Playwright, same machine. Self-signed cert accepted via
  `ignoreHTTPSErrors`. Firefox and WebKit later.
- Clients, each the path a web team would actually ship:

| Contender | Browser client |
|---|---|
| `webrpc-*` | webrpc-gen `-target=typescript` client, `fetch` + `JSON.parse` |
| `rest`, `grpc-gateway` | hand-written `fetch` + `JSON.parse` |
| `connect-json`, `connect-proto` | `@connectrpc/connect-web` Connect transport, `useBinaryFormat` false / true |
| `connect-grpcweb` | `@connectrpc/connect-web` gRPC-Web transport |
| `grpc-web` | official `grpc-web` npm client + `google-protobuf`, through Envoy |
| `twirp-json`, `twirp-proto` | `fetch` + `@bufbuild/protobuf` (`toJson`/`fromBinary`) |

- One static page per client, bundled with esbuild, served by the bench runner.
- Metrics, measured in the page:
  1. End-to-end latency p50 / p90 / p99 per call (`performance.now()` around the client call,
     including encode and decode), at a fixed call rate.
  2. Max calls/s from one tab (N concurrent calls in flight), and from K tabs.
  3. Client CPU per call: encode + decode only, on the same 13.9 KB fixture, no network
     (`JSON.parse`/`JSON.stringify` vs `fromBinary`/`toBinary` vs `deserializeBinary`).
  4. JS bundle size per client, minified + gzipped.
- Browser connection rules apply as-is: 6 connections per host on HTTP/1.1, 1 on HTTP/2.
- Rounds interleaved across contenders, same as the server-cost runs.

## Transports

- HTTP/1.1: cleartext, keep-alive. What a browser uses against a plain HTTP/1.1 endpoint or
  through many dev and proxy setups.
- HTTP/2 + TLS: TLS 1.3, ECDSA P-256 self-signed cert, keep-alive. Browsers only speak HTTP/2
  over TLS, so there is no h2c column.
- Handshakes are excluded from latency; connections are warmed up first.
- Internal hops (gateway → gRPC, Envoy → gRPC) use h2c over loopback, as typically deployed.
- Hypotheses to test:
  1. HTTP/1.1 vs HTTP/2 + TLS shows the transport cost, and it may outweigh encoding cost.
  2. The extra hop in grpc-gateway and grpc-web costs more than JSON encoding saves.

## User-flow and API impact

- No change to webrpc itself. This repo pins a released `webrpc-gen`.
- webrpc.io charts become:
  1. Throughput, per transport.
  2. p99 latency, per transport.
  3. Wire size.
  4. Streaming.
  The website change is a separate PR in the website repo.
- `results/<run>/summary.json` matches the website `charts` shape, so the site copies it as-is.

## API shape

`schema/timeline.ridl` and `schema/timeline.proto` live side by side in `schema/`, same shape,
field for field.

### `schema/timeline.ridl`

```ridl
webrpc = v1

name = timeline
version = v1.0.0
basepath = /rpc

struct User
  - id: string
  - username: string
  - name: string
  - description: string
  - profileImageUrl: string
  - verified: bool
  - followersCount: int64
  - followingCount: int64
  - createdAt: timestamp

struct Metrics
  - retweetCount: int64
  - replyCount: int64
  - likeCount: int64
  - quoteCount: int64
  - impressionCount: int64

struct Entities
  - hashtags: []string
  - mentions: []string
  - urls: []string

struct Tweet
  - id: string
  - text: string
  - lang: string
  - createdAt: timestamp
  - author: User
  - metrics: Metrics
  - entities: Entities
  - mediaUrls: []string
  - replyToId?: string

struct TimelineRequest
  - userId: string
  - cursor: string
  - limit: int32
  - excludeReplies: bool
  - seenIds: []string

service Timeline
  - GetTimeline(req: TimelineRequest) => (tweets: []Tweet, nextCursor: string)
  - StreamTimeline(req: TimelineRequest) => stream (tweet: Tweet)
```

### `schema/timeline.proto`

```proto
syntax = "proto3";

package timeline.v1;

option go_package = "github.com/webrpc/benchmarks/gen/pb;pb";

import "google/api/annotations.proto";
import "google/protobuf/timestamp.proto";

message User {
  string id = 1;
  string username = 2;
  string name = 3;
  string description = 4;
  string profile_image_url = 5;
  bool verified = 6;
  int64 followers_count = 7;
  int64 following_count = 8;
  google.protobuf.Timestamp created_at = 9;
}

message Metrics {
  int64 retweet_count = 1;
  int64 reply_count = 2;
  int64 like_count = 3;
  int64 quote_count = 4;
  int64 impression_count = 5;
}

message Entities {
  repeated string hashtags = 1;
  repeated string mentions = 2;
  repeated string urls = 3;
}

message Tweet {
  string id = 1;
  string text = 2;
  string lang = 3;
  google.protobuf.Timestamp created_at = 4;
  User author = 5;
  Metrics metrics = 6;
  Entities entities = 7;
  repeated string media_urls = 8;
  optional string reply_to_id = 9;
}

message TimelineRequest {
  string user_id = 1;
  string cursor = 2;
  int32 limit = 3;
  bool exclude_replies = 4;
  repeated string seen_ids = 5;
}

message TimelineResponse {
  repeated Tweet tweets = 1;
  string next_cursor = 2;
}

message StreamTimelineResponse {
  Tweet tweet = 1;
}

service Timeline {
  rpc GetTimeline(TimelineRequest) returns (TimelineResponse) {
    option (google.api.http) = {
      post: "/v1/timeline"
      body: "*"
    };
  }
  rpc StreamTimeline(TimelineRequest) returns (stream StreamTimelineResponse);
}
```

protojson emits lowerCamelCase names (`profileImageUrl`), so grpc-gateway JSON matches webrpc JSON.

### `rest`

`POST /v1/timeline` with the `TimelineRequest` JSON body, returns `{tweets, nextCursor}`.
Hand-written Go structs with `json` tags, no codegen. Same route as grpc-gateway.

### Payload

Synthetic, seeded, no real Twitter/X data.
- Request: 50 `seenIds`, about 1–2 KB of JSON.
- Response: 20 tweets with author, metrics, entities, about 12–15 KB of JSON.

### Layout

```
schema/      timeline.ridl, timeline.proto
gen/         generated code, checked in (webrpcjsonv1/, webrpcjsonv2/, webrpcsonic/, pb/, gateway/)
fixture/     seeded payload generator
servers/     webrpc-jsonv1, webrpc-jsonv2, webrpc-sonic, rest, grpc-gateway, grpc (backend for grpc-web), connect, twirp
envoy/       envoy.yaml for grpc-web
loadgen/     one Go client binary
micro/       go test -bench
certs/       generated self-signed cert (gitignored)
scripts/     run.sh
results/     <YYYY-MM-DD>-<webrpc-version>/ raw + meta.json + summary.json
```

## Method rules

- Servers do no work besides decode → return a prebuilt fixture → encode.
- Every browser-facing server takes `-transport=http1|h2tls`.
- Published numbers come from GitHub Actions standard runners (4 vCPU), free for public repos.
  Anyone can rerun the same workflow. Absolute numbers are noisy; relative ones hold, because every
  contender runs in the same job on the same VM.
- Two jobs: `ubuntu-24.04` (x86_64) and `ubuntu-24.04-arm` (arm64). Both are published, labeled by arch.
- Pinning on 4 vCPU (`taskset`): server on cores 0–1 (`GOMAXPROCS=2`), loadgen on cores 2–3.
  Envoy shares the server's cores 0–1, like a sidecar sharing a pod's CPU.
- Latency runs are open-loop at a fixed rate, to avoid coordinated omission. Every call is dispatched
  on its own at its intended time. A round is flagged if it reaches under 97% of the target rate or its
  send lag p99 exceeds 1 ms.
  One rate for all: 50% of the lowest median max RPS across all contenders and both transports,
  so nobody is saturated. The rate and concurrency are printed in every latency chart.
- Throughput is end to end (Go client + server, N concurrent calls), not server-only. The loadgen runs
  with `GOMAXPROCS=2` on its two pinned CPUs, and loadgen and server CPU time are recorded per round.
- Each measurement: 10 s warmup, then 10 rounds × 10 s. Rounds are interleaved round-robin
  across contenders, so a noisy minute hits everyone. Report the median and the min–max spread.
- A result with spread above 15% is flagged in `summary.json`, not hidden.
- Concurrency (`-concurrency`, default 64) is the same for every contender. On HTTP/2 all workers share
  one connection and one `http.Transport`, as a browser does. On HTTP/1.1 each concurrent call has its own connection.
- Contender order is shuffled per round and transport order per run, from a recorded seed.
- A failed request is counted. A round over 0.1% errors is retried once, then fails the run.
- Sonic is tuned for amd64; its arm64 path may be slower. The x86_64 and arm64 results show the gap
  instead of hiding it. Verify sonic's current arm64 support in step 6 and note it in the README.
- `meta.json` records runner image, CPU model (`lscpu`), cores, kernel, Go version, Envoy version,
  webrpc-gen version, dependency versions, commit SHA.

## Steps

1. **Scaffold.** `go.mod` (`github.com/webrpc/benchmarks`, Go 1.27). `tool` directives for
   `webrpc-gen`, `buf`, `protoc-gen-go`, `protoc-gen-go-grpc`, `protoc-gen-grpc-gateway`,
   so no system install is needed. Makefile targets: `generate`, `certs`, `micro`, `bench`, `clean`.
   Verify: `go tool webrpc-gen -version` and `go tool buf --version` print versions.
2. **Schemas + codegen.** Add both schemas. `make generate` writes three webrpc packages
   (one per `-json` flag), `gen/pb` and `gen/gateway`. `WEBRPC_GEN=<path>` overrides the pinned binary.
   Verify: `make generate && git diff --exit-code` is clean; `go build ./...` passes.
3. **Fixture.** Seeded generator builds one neutral payload and maps it to each generated type set.
   Verify: test asserts request JSON is 1–2 KB and response JSON is 12–15 KB.
4. **Servers + transports.** Six `main.go` files: five browser-facing servers with `-addr` and
   `-transport`, plus the h2c gRPC backend for Envoy. `make certs` creates the TLS cert.
   Verify: smoke test calls each contender on both transports and checks the decoded
   response equals the fixture.
5. **grpc-web.** `envoy/envoy.yaml` with the `grpc_web` filter, listening on HTTP/1.1 and HTTP/2 + TLS,
   upstream h2c to the gRPC server.
   Verify: connect-go gRPC-Web client call through Envoy returns the fixture.
6. **Micro benchmarks.** Encode and decode of request and response for stdlib v1, v2, sonic,
   protobuf (grpc-web), and protojson (grpc-gateway).
   Verify: `go test -bench . -benchmem ./micro` reports ns/op, B/op, allocs/op for all five.
7. **Loadgen.** Flags `-target`, `-transport`, `-mode=max|rate|size`, `-rate`, `-duration`, `-conns`.
   Uses the generated webrpc clients, `net/http` for REST and grpc-gateway, and the connect-go
   client for gRPC-Web. HDR histogram. One JSON line per run.
   `-mode=size` reports response bytes with gzip off and on.
   Verify: 5 s run against each contender × transport prints RPS, p50/p90/p99, bytes.
8. **Runner.** `scripts/run.sh` builds, starts each server (and Envoy) pinned, runs warmup, max,
   rate, size for every contender × transport, writes `results/<run>/`, derives `summary.json`.
   `-quick` runs 1 round × 5 s for local iteration.
   Verify: `-quick` finishes in under 5 minutes; a full run (22 pairs) in under 90.
9. **README.** Method, hardware, versions, how to reproduce, how to read the results.
   Verify: a fresh clone follows the README to a finished run without other steps.
10. **CI workflow.** `.github/workflows/bench.yml`: `workflow_dispatch` plus a weekly schedule.
    Matrix: `ubuntu-24.04`, `ubuntu-24.04-arm`. Installs Envoy, runs `scripts/run.sh`, uploads
    `results/<run>/` as an artifact. A maintainer commits the results to publish them.
    Verify: a manual dispatch finishes on both runners and uploads both artifacts.
11. **First published run.** Commit both artifacts under `results/`.
    Verify: `summary.json` loads into the website `charts` array unchanged.
12. **Streaming (follow-up PR).** `StreamTimeline` on the three webrpc servers, grpc-gateway
    (newline-delimited JSON) and grpc-web, on both transports. Server streams 1,000 tweets.
    Measure msgs/s on 1 and 100 concurrent streams, and time to first message.
    REST is excluded: no fair equivalent.
    Verify: loadgen `-mode=stream` reports all metrics for five contenders.

## Out of scope

- Service-to-service (native gRPC, h2c between backends).
- Envoy gRPC-JSON transcoder (later).
- Non-Go targets.
- TLS handshake cost (connection setup), mTLS.
- A perf-regression gate in webrpc CI.
- The webrpc.io change itself (separate PR in the website repo).

## Open questions

None.
