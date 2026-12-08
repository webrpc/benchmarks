# Browser benchmark pages

`pnpm build` writes `dist/`: one `<contender>.js` per contender (harness + client), `codec.js`,
`bench.html` and `sizes.json`. The server serves `dist/` under `/bench/` with
`Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Embedder-Policy: require-corp` and
`Cross-Origin-Resource-Policy: same-origin`, so `crossOriginIsolated` is true and
`performance.now()` has full resolution. A page on another origin (`?base=`) needs CORS or CORP
from that origin to load under COEP.

Open `bench.html?client=<contender>` (optionally `&base=<api origin>`) or `bench.html?codec=1`.

## Page API (`window.bench`)

- `ready`: resolves when the client is created.
- `warmup({calls, concurrency})`: pass the concurrency you will measure, so every connection exists
  before timing. Runs at least `concurrency` calls. Returns `{calls, errors}`.
- `runMax({durationMs, concurrency, callTimeoutMs?})`: closed loop. Only completions inside the
  window count; later ones are `late`. Returns `{calls, errors, timedOut, late, elapsedMs, concurrency, failed}`.
  On HTTP/1.1 Chromium opens at most 6 connections per host, so concurrency above 6 queues in the browser.
- `runRate({durationMs, ratePerSec, drainTimeoutMs?})`: open loop. A Worker drives the schedule; the
  page never spins. Every call has an AbortController; at the drain timeout outstanding calls are
  aborted and counted in `timedOut`. Returns only after every call settled.
  Result: `scheduled, completed, timedOut, errors, failed, latenciesMs` (from the intended start),
  `latenciesFromActualMs`, `dispatchLagMs {p50,p99,max}` (the Worker's tick time, stamped in the Worker, minus the intended start: schedule accuracy), `deliveryLagMs` (page receives the tick minus the Worker's stamp: main-thread delay, which stays in the latency),
  `achievedRate` (completed / (last completion - first intended start)), `elapsedMs`.
  `failed` is true if any call timed out or errored. A large dispatch lag p99 means the
  schedule itself ran late (noisy host): report it next to the latency. Delivery lag is already in the latency.
- `validate()`: one untimed call; returns `{got, want}` normalized views of the decoded response and
  of `response.json`. They must be deep-equal.
- `runCodec({warmupMs?=1000, rounds?=7, minBatchMs?=20})`: codec micro benchmark (codec page only).
  Every function is warmed for `warmupMs`, then `rounds` rounds run in random order, one batch of at
  least `minBatchMs` per function per round. Each iteration adds an output-derived value to a checksum
  that is verified after the batch, and each op's output is deep-checked against the fixture first.
  Result: `{crossOriginIsolated, rounds, warmupMs, minBatchMs, shortBatches, ops}` where
  `ops[name] = {encode, decode}` and each is `{medianUs, minUs, maxUs, samplesUs, batchSize}`.
  Result also has `seed` (replays the round order), `userAgent`, `chromiumVersion`, `typedDecodeNote`, and per
  op `decodeReturns` (`plain-object` or `typed-message`). webrpc's TS client really does `JSON.parse` and
  returns the plain object, so the json op is not typed; do not compare it with typed decodes without saying so.
- `ready` rejects, and `runCodec` throws, when the page is not `crossOriginIsolated`: timers would be coarse.
- `lastError`: first error message seen.

## `dist/sizes.json`

Bytes. Gzip is level 9, measured on each bundle on its own; sizes are never subtracted.

- `page`: `bench.html`.
- `harness`: harness and scheduler worker alone, for reference.
- `contenders.<name>.client`: standalone client-only bundle (client module plus the generated code it
  needs, no harness, fixture loading or validation helpers), `{minBytes, gzipBytes}`.
- `contenders.<name>.script`: `<name>.js` as served (harness + client), `{minBytes, gzipBytes}`.
- `contenders.<name>.shippedGzipBytes`: `page.gzipBytes + script.gzipBytes`, what the browser downloads.
  This is the headline size; `client` is secondary.
- Each contender has its own client module, so a bundle carries only its protocol (no gRPC-Web transport in
  Connect JSON; the Twirp transport carries both its JSON and binary paths, chosen by `sendJson`). The `google/api/annotations` descriptor stays: stubbing it broke the protobuf-es clients at load..
  `connect-web` itself still bundles both Connect codecs, which a contender cannot avoid.
- `codec`: `codec.js`; a benchmark bundle, not a shipped size.

## Twirp client

Twirp core has no JS/TS client; its README lists community ones. `make generate` runs `protoc-gen-ts` from
`@protobuf-ts/plugin` 2.11.1 to write `web/gen/protobuf-ts/`, and `src/clients/twirp-{json,proto}.ts` call the generated
`TimelineClient` through `@protobuf-ts/twirp-transport` 2.11.1 (`sendJson` true / false). Messages use the protobuf-ts
runtime, so the codec micro measures `protobuf-ts` ops for Twirp, not protobuf-es.

## grpc-gateway client

grpc-gateway ships no JS client. `make generate` runs `protoc-gen-openapiv2` (pinned in `go.mod`) to write
`gen/openapi/timeline.swagger.json`, converts it to OpenAPI 3 with `swagger2openapi`, and runs `openapi-typescript`
to write `web/gen/openapi/timeline.ts`. `src/clients/grpc-gateway.ts` calls `POST /v1/timeline` through
`openapi-fetch` with those types. The converters live in `tools/openapi` because `openapi-typescript` needs
TypeScript 5's compiler API, which the TypeScript 7 typecheck compiler lacks. REST keeps the hand-written fetch.

## Smoke

`node smoke.mjs [--base <envoy origin>] [contender ...]` after `pnpm build` and `go build -o bin/ ./servers/...`.
`grpc-web` is skipped unless `--base` names Envoy's origin (`http://127.0.0.1:18080` or `https://127.0.0.1:18443`).

## Runner

```
node runner.mjs --url 'https://127.0.0.1:8443/bench/bench.html?client=rest' --mode max|rate|codec \
  --duration-ms 5000 --concurrency 6 --rate 200 --tabs 1 --warmup-calls 100 --out result.json
```

Headless Chromium, HTTPS errors ignored (self-signed certs), timer-throttling flags on. One JSON object on
stdout; `--out` gets the full result (raw latencies, every codec round). `max` splits the concurrency over
`--tabs` and sums completed calls; `rate` splits the rate and merges latencies into p50/p90/p99 (from the
intended start). It records the Chromium version and `crossOriginIsolated`, and exits 1 if `validate()`
fails, a tab is not isolated, or errors exceed 0.1%. Chromium's own connection limits apply.
