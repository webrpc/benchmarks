# webrpc benchmarks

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
