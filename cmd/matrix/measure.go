package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/webrpc/benchmarks/matrix/go/hist"
)

// cell is one client x server pair. It keeps every run per in-flight value across rounds.
type cell struct {
	client, server string
	host           *host
	status, reason string
	runs           map[int][]runOut
	fails          map[int][]string // driver errors per in-flight value, one per failed round
	errors         int64
	failedRuns     int
}

// runOut is one measured run: one driver process or one browser runner call.
type runOut struct {
	requests, errors int64
	rps              float64
	hist             hist.Hist
	p50, p99         float64 // browser only; the browser runner reports percentiles, not a histogram
	window           float64 // seconds
	cliWindow        float64 // the driver's own measure window in seconds (elapsed_s)
	srvCPU, cliCPU   float64 // CPU seconds over the window
	srvThreads       int
	cliThreads       int // 0 when the client side is not sampled (browser)
}

// driverSummary is the JSON line a load driver prints after "end".
type driverSummary struct {
	Requests int64     `json:"requests"`
	Errors   int64     `json:"errors"`
	ElapsedS float64   `json:"elapsed_s"`
	Hist     hist.Hist `json:"hist"`
	CPUS     float64   `json:"cpu_s"`
}

// browserSummary is the JSON web/runner.mjs prints on stdout.
type browserSummary struct {
	OK          bool     `json:"ok"`
	Failures    []string `json:"failures"`
	Calls       int64    `json:"calls"`
	Errors      int64    `json:"errors"`
	CallsPerSec float64  `json:"callsPerSec"`
	P50Ms       float64  `json:"p50Ms"`
	P99Ms       float64  `json:"p99Ms"`
}

type job struct {
	c *cell
	w int
}

func ms(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// logFile creates a file in the run's logs directory.
func (e *env) logFile(name string) (*os.File, error) {
	return os.Create(filepath.Join(e.logDir, name))
}

// driverCmd is the load driver for one client. Node and Python split W and C over K processes;
// Go gets GOMAXPROCS=K; Rust gets tokio worker threads K.
func (e *env) driverCmd(client, url string, W, C int) *exec.Cmd {
	common := []string{"--url", url, "--workers", strconv.Itoa(W), "--conns", strconv.Itoa(C),
		"--warmup-ms", ms(e.o.warmup), "--duration-ms", ms(e.o.duration)}
	K := strconv.Itoa(e.K)
	switch client {
	case hostGo:
		cmd := exec.Command(e.path("bin/matrix-go-client"), append(common, "--procs", K)...)
		cmd.Env = withEnv(os.Environ(), "GOMAXPROCS="+K)
		return cmd
	case hostRust:
		return exec.Command(e.path("matrix/rust/target/release/client"), append(common, "--threads", K)...)
	case hostNode:
		return exec.Command("node", append([]string{e.path("matrix/node/dist/client.js")}, append(common, "--procs", K)...)...)
	default: // python
		cmd := exec.Command(e.path("matrix/python/.venv/bin/python"), append([]string{"client.py"}, append(common, "--procs", K)...)...)
		cmd.Dir = e.path("matrix/python")
		return cmd
	}
}

// serviceRun runs one driver against h with W calls in flight and samples CPU at its start and end lines.
func (e *env) serviceRun(client string, h *host, W int, logName string) (runOut, error) {
	cmd := e.driverCmd(client, "http://"+h.addr(), W, minInt(W, maxConns))
	pr, pw, err := os.Pipe()
	if err != nil {
		return runOut{}, err
	}
	defer pr.Close()
	logf, err := e.logFile(logName)
	if err != nil {
		return runOut{}, err
	}
	defer logf.Close()
	cmd.Stdout, cmd.Stderr = pw, logf
	p, err := start(client+"-driver", cmd)
	pw.Close()
	if err != nil {
		return runOut{}, err
	}

	quit := make(chan struct{})
	readerDone := make(chan struct{})
	// The reader must be done before pr closes, or its Scan fails with "file already closed".
	defer func() {
		p.stop()
		close(quit)
		select {
		case <-readerDone:
		case <-time.After(2 * time.Second):
		}
		pr.Close()
	}()
	lines := make(chan string, 16)
	go func() {
		defer close(readerDone)
		defer close(lines)
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-quit:
				return
			}
		}
		select {
		case <-quit:
		default:
			if err := sc.Err(); err != nil {
				fmt.Fprintf(os.Stderr, "reading %s output: %v\n", logName, err)
			}
		}
	}()

	timeout := time.NewTimer(e.o.warmup + e.o.duration + time.Minute)
	defer timeout.Stop()
	srvM := newMeter(h.p.pid())
	var t0, t1 time.Time
	var s0, s1 float64
	var sum *driverSummary
	for sum == nil {
		select {
		case <-e.ctx.Done():
			return runOut{}, e.ctx.Err()
		case <-timeout.C:
			return runOut{}, fmt.Errorf("driver timed out, see logs/%s", logName)
		case line, ok := <-lines:
			if !ok {
				return runOut{}, fmt.Errorf("driver ended before its summary, see logs/%s", logName)
			}
			switch {
			case line == "start":
				srvM.sample()
				s0, t0 = srvM.total(), time.Now()
			case line == "end" && !t0.IsZero():
				srvM.sample()
				s1, t1 = srvM.total(), time.Now()
			case strings.HasPrefix(line, "{"):
				var s driverSummary
				if err := json.Unmarshal([]byte(line), &s); err != nil {
					return runOut{}, fmt.Errorf("bad summary: %v, see logs/%s", err, logName)
				}
				sum = &s
			}
		}
	}
	if t0.IsZero() || t1.IsZero() {
		return runOut{}, fmt.Errorf("driver printed no start or end line, see logs/%s", logName)
	}
	rps := 0.0
	if sum.ElapsedS > 0 {
		rps = float64(sum.Requests) / sum.ElapsedS
	}
	return runOut{
		requests: sum.Requests, errors: sum.Errors, rps: rps, hist: sum.Hist,
		window: t1.Sub(t0).Seconds(), cliWindow: sum.ElapsedS, srvCPU: s1 - s0, cliCPU: sum.CPUS,
		srvThreads: e.S, cliThreads: e.K,
	}, nil
}

// browserRun runs web/runner.mjs against the same-origin bench page of the browser host.
// Only the server side is sampled; the browser's own CPU is not.
func (e *env) browserRun(h *host, W int, logName string) (runOut, error) {
	url := fmt.Sprintf("http://%s/bench/bench.html?client=webrpc-sonic", h.addr())
	cmd := exec.Command("node", e.path("web/runner.mjs"), "--url", url, "--mode", "max",
		"--duration-ms", ms(e.o.duration), "--concurrency", strconv.Itoa(W),
		"--tabs", "1", "--warmup-calls", "200")
	cmd.Dir = e.root
	var stdout bytes.Buffer
	logf, err := e.logFile(logName)
	if err != nil {
		return runOut{}, err
	}
	defer logf.Close()
	// runner.mjs marks its measure window on stderr; the server is sampled at those marks,
	// not over the whole run, which also covers browser launch and warmup.
	srvM := newMeter(h.p.pid())
	var s0, s1 float64
	var sawStart, sawEnd bool
	cmd.Stdout = &stdout
	cmd.Stderr = &lineWriter{w: logf, onLine: func(line string) {
		switch line {
		case "matrix:measure-start":
			srvM.sample()
			s0, sawStart = srvM.total(), true
		case "matrix:measure-end":
			srvM.sample()
			s1, sawEnd = srvM.total(), true
		}
	}}
	p, err := start("browser-runner", cmd)
	if err != nil {
		return runOut{}, err
	}
	defer p.stop()
	select {
	case <-p.done:
	case <-e.ctx.Done():
		return runOut{}, e.ctx.Err()
	case <-time.After(e.o.warmup + e.o.duration + 3*time.Minute):
		return runOut{}, fmt.Errorf("browser runner timed out, see logs/%s", logName)
	}

	srvCPU, srvThreads := s1-s0, e.S
	if !sawStart || !sawEnd {
		// An older runner without markers: no honest window, so report no server CPU.
		srvCPU, srvThreads = 0, 0
	}

	var r browserSummary
	if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
		return runOut{}, fmt.Errorf("runner output: %v, see logs/%s", err, logName)
	}
	if !r.OK {
		return runOut{}, fmt.Errorf("runner: %s", strings.Join(r.Failures, "; "))
	}
	return runOut{
		requests: r.Calls, errors: r.Errors, rps: r.CallsPerSec, p50: r.P50Ms, p99: r.P99Ms,
		window: e.o.duration.Seconds(), srvCPU: srvCPU, srvThreads: srvThreads,
	}, nil
}

// lineWriter passes bytes through and calls onLine for each complete line.
type lineWriter struct {
	w      io.Writer
	onLine func(string)
	buf    []byte
}

func (l *lineWriter) Write(b []byte) (int, error) {
	n, err := l.w.Write(b)
	l.buf = append(l.buf, b...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			return n, err
		}
		l.onLine(string(l.buf[:i]))
		l.buf = l.buf[i+1:]
	}
}

// settle marks a cell failed when some in-flight value never produced a run; other failed rounds
// only count. It is meant to run once, after the last round.
func (c *cell) settle(ws []int) {
	for _, fs := range c.fails {
		c.failedRuns += len(fs)
	}
	if c.status != "ok" {
		return
	}
	for _, w := range ws {
		if len(c.runs[w]) == 0 && len(c.fails[w]) > 0 {
			c.status = "failed"
			c.reason = fmt.Sprintf("W=%d: all %d round(s) failed, last: %s", w, len(c.fails[w]), c.fails[w][len(c.fails[w])-1])
			return
		}
	}
}

// round runs every runnable cell at every in-flight value once, in shuffled order.
func (e *env) round(r int) error {
	var jobs []job
	for _, c := range e.cells {
		if c.status != "ok" {
			continue
		}
		ws := e.o.inflight
		if c.client == hostBrowser {
			ws = []int{browserInflight}
		}
		for _, w := range ws {
			jobs = append(jobs, job{c, w})
		}
	}
	e.rng.Shuffle(len(jobs), func(i, j int) { jobs[i], jobs[j] = jobs[j], jobs[i] })
	fmt.Printf("round %d/%d: %d runs\n", r, e.o.rounds, len(jobs))

	for i, j := range jobs {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		if j.c.status != "ok" {
			continue
		}
		name := fmt.Sprintf("r%d-%s-on-%s-W%d.log", r, j.c.client, j.c.server, j.w)
		var out runOut
		var err error
		if j.c.client == hostBrowser {
			out, err = e.browserRun(j.c.host, j.w, name)
		} else {
			out, err = e.serviceRun(j.c.client, j.c.host, j.w, name)
		}
		if err != nil {
			if e.ctx.Err() != nil {
				return e.ctx.Err()
			}
			if j.c.fails == nil {
				j.c.fails = map[int][]string{}
			}
			j.c.fails[j.w] = append(j.c.fails[j.w], fmt.Sprintf("round %d: %v", r, err))
			fmt.Printf("%2d/%d  %s -> %s W=%d failed: %v\n", i+1, len(jobs), j.c.client, j.c.server, j.w, err)
			continue
		}
		j.c.runs[j.w] = append(j.c.runs[j.w], out)
		j.c.errors += out.errors
		fmt.Printf("%2d/%d  %s -> %s W=%-4d %s req/s  errors %d\n",
			i+1, len(jobs), j.c.client, j.c.server, j.w, commas(int64(out.rps)), out.errors)
	}
	return nil
}
