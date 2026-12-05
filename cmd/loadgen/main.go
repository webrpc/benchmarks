// Command loadgen measures one contender on one transport and prints one JSON line.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/webrpc/benchmarks/internal/prof"
	"github.com/webrpc/benchmarks/loadgen"
)

func main() {
	var cfg loadgen.Config
	flag.StringVar(&cfg.Target, "target", "", "one of: "+strings.Join(loadgen.Targets(), ", "))
	flag.StringVar(&cfg.Transport, "transport", loadgen.HTTP1, "http1 or h2tls")
	flag.StringVar(&cfg.Mode, "mode", "max", "max, rate or size")
	flag.IntVar(&cfg.Rate, "rate", 0, "requests per second (rate mode)")
	flag.DurationVar(&cfg.Duration, "duration", 10*time.Second, "measurement length")
	flag.IntVar(&cfg.Concurrency, "concurrency", 64, "concurrent calls: h2tls shares one connection, http1 uses one connection per call")
	flag.IntVar(&cfg.Concurrency, "conns", 64, "alias of -concurrency")
	flag.StringVar(&cfg.Addr, "addr", "127.0.0.1:8080", "server host:port")
	flag.StringVar(&cfg.Cert, "cert", "certs/cert.pem", "certificate to trust (h2tls)")
	pf := prof.Register()
	flag.Parse()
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
