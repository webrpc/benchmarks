// Command client is the Go load driver for the webrpc matrix.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/webrpcsonic"
	"github.com/webrpc/benchmarks/matrix/go/hist"
)

type worker struct {
	requests int64
	errors   int64
	hist     hist.Hist
}

type summary struct {
	Requests int64     `json:"requests"`
	Errors   int64     `json:"errors"`
	ElapsedS float64   `json:"elapsed_s"`
	Hist     hist.Hist `json:"hist"`
	CPUS     float64   `json:"cpu_s"`
}

// cpuSeconds is the user+sys CPU time this process has used so far.
func cpuSeconds() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
}

func main() {
	url := flag.String("url", "", "server base URL, e.g. http://127.0.0.1:8080")
	workers := flag.Int("workers", 1, "calls in flight (W)")
	conns := flag.Int("conns", 1, "max connections to the server (C)")
	_ = flag.Int("procs", 1, "ignored: Go runs one process, GOMAXPROCS comes from the env")
	warmupMS := flag.Int("warmup-ms", 2000, "warmup before the measure window")
	durationMS := flag.Int("duration-ms", 10000, "measure window")
	flag.Parse()
	if *url == "" || *workers < 1 || *conns < 1 {
		fmt.Fprintln(os.Stderr, "need --url and --workers >= 1, --conns >= 1")
		os.Exit(2)
	}

	// DisableCompression keeps service-to-service cells gzip-free, matching the server's -gzip=false.
	tr := &http.Transport{
		MaxConnsPerHost:     *conns,
		MaxIdleConnsPerHost: *conns,
		DisableCompression:  true,
	}
	client := webrpcsonic.NewTimelineClient(*url, &http.Client{Transport: tr})
	req := fixture.WebrpcSonicRequest()

	warmup := time.Duration(*warmupMS) * time.Millisecond
	measure := time.Duration(*durationMS) * time.Millisecond
	mStart := time.Now().Add(warmup)
	mEnd := mStart.Add(measure)
	ctx, cancel := context.WithDeadline(context.Background(), mEnd)
	defer cancel()

	fmt.Println("ready")

	ws := make([]worker, *workers)
	var wg sync.WaitGroup
	for i := range ws {
		ws[i].hist = hist.Hist{}
		wg.Add(1)
		go func(w *worker) {
			defer wg.Done()
			for ctx.Err() == nil {
				s := time.Now()
				_, _, err := client.GetTimeline(ctx, req)
				now := time.Now()
				// Calls outside the window, including ones cut off by the deadline, are not counted.
				if now.Before(mStart) || now.After(mEnd) {
					continue
				}
				w.requests++
				if err != nil {
					w.errors++
					continue
				}
				w.hist.Add(now.Sub(s).Microseconds())
			}
		}(&ws[i])
	}

	time.Sleep(time.Until(mStart))
	cpu0 := cpuSeconds()
	fmt.Println("start")
	time.Sleep(time.Until(mEnd))
	cpuS := cpuSeconds() - cpu0
	fmt.Println("end")
	wg.Wait()

	out := summary{ElapsedS: measure.Seconds(), Hist: hist.Hist{}, CPUS: cpuS}
	for i := range ws {
		out.Requests += ws[i].requests
		out.Errors += ws[i].errors
		out.Hist.Merge(ws[i].hist)
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
