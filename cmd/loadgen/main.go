// Command loadgen measures one contender on one transport and prints one JSON line.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/webrpc/benchmarks/internal/prof"
	"github.com/webrpc/benchmarks/loadgen"
)

func main() {
	var cfg loadgen.Config
	flag.StringVar(&cfg.Target, "target", "", "one of: "+strings.Join(loadgen.Targets(), ", "))
	flag.StringVar(&cfg.Transport, "transport", loadgen.HTTP1, "http1 or h2tls")
	flag.StringVar(&cfg.Mode, "mode", "max", "max, rate, size or check")
	flag.IntVar(&cfg.Rate, "rate", 0, "requests per second (rate mode)")
	flag.DurationVar(&cfg.Duration, "duration", 10*time.Second, "measurement length")
	flag.IntVar(&cfg.Concurrency, "concurrency", 64, "calls in flight; on http1 the ones above -conns queue for a connection")
	flag.IntVar(&cfg.Conns, "conns", 0, "http1 connections per host (default 6, like Chrome); h2tls always uses 1")
	flag.StringVar(&cfg.Addr, "addr", "127.0.0.1:8080", "server host:port")
	flag.StringVar(&cfg.Cert, "cert", "certs/cert.pem", "certificate to trust (h2tls)")
	flag.Float64Var(&cfg.MaxSendLagMs, "max-send-lag-ms", loadgen.DefaultMaxSendLagMs, "flag a paced round whose send lag p99 exceeds this")
	gzip := flag.Bool("gzip", true, "check: expect and assert gzipped responses; false for servers run with gzip off")
	pids := flag.String("server-pids", "", "comma-separated server PIDs whose CPU is sampled over the timed window")
	pf := prof.Register()
	flag.Parse()
	cfg.NoGzip = !*gzip
	for _, p := range strings.Split(*pids, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			cfg.ServerPIDs = append(cfg.ServerPIDs, n)
		}
	}
	stop := pf.Start()

	res, err := loadgen.Run(cfg)
	stop()
	if b, jerr := json.Marshal(res); jerr == nil {
		fmt.Println(string(b))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadgen: FAILED:", err)
		os.Exit(1)
	}
}
