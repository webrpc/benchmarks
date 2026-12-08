// Command matrix runs the webrpc language matrix: every client against every server, plus the browser against every server.
// It builds the hosts and drivers, runs the cells in shuffled rounds and writes matrix.json and matrix.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type options struct {
	rounds   int
	warmup   time.Duration
	duration time.Duration
	inflight []int
	quick    bool
	out      string
}

// env is the state of one matrix run. Only the main goroutine touches it.
type env struct {
	ctx     context.Context
	o       options
	root    string
	outDir  string
	logDir  string
	perf    int
	S, K    int
	rng     *rand.Rand
	procs   []*proc
	hosts   map[string]*host
	cells   []*cell
	reqBody []byte
	goBody  []byte
	posts   int
	started time.Time
}

func main() {
	var o options
	var inflight string
	flag.IntVar(&o.rounds, "rounds", 5, "rounds; each runs every cell x in-flight once, in shuffled order")
	flag.DurationVar(&o.warmup, "warmup", 2*time.Second, "warmup per run")
	flag.DurationVar(&o.duration, "duration", 10*time.Second, "measure window per run")
	flag.StringVar(&inflight, "inflight", "16,64,256,1024", "calls in flight (W) to sweep, comma-separated")
	flag.BoolVar(&o.quick, "quick", false, "1 round, 1 s warmup, 5 s measure")
	flag.StringVar(&o.out, "out", "", "results directory (default results/<timestamp>)")
	flag.Parse()

	ws, err := parseInflight(inflight)
	if err != nil {
		fail(err)
	}
	o.inflight = ws
	if o.quick {
		o.rounds, o.warmup, o.duration = 1, time.Second, 5*time.Second
	}
	if o.out == "" {
		o.out = filepath.Join("results", time.Now().Format("20060102-150405"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "matrix:", err)
	os.Exit(1)
}

func parseInflight(s string) ([]int, error) {
	var out []int
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || n < 1 {
			return nil, fmt.Errorf("-inflight: %q is not a positive integer", f)
		}
		out = append(out, n)
	}
	return out, nil
}

// run owns every child process: cleanup kills their groups on return, error, or signal.
func run(ctx context.Context, o options) (err error) {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return fmt.Errorf("run from the repo root (no go.mod in %s)", root)
	}
	e := &env{ctx: ctx, o: o, root: root, started: time.Now(), hosts: map[string]*host{}}
	e.rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	e.outDir = filepath.Join(root, o.out)
	e.logDir = filepath.Join(e.outDir, "logs")
	if err := os.MkdirAll(e.logDir, 0o755); err != nil {
		return err
	}
	defer e.cleanup()

	e.perf = perfCores()
	e.S = max1(e.perf / 2)
	e.K = e.S

	if err := e.build(); err != nil {
		return err
	}
	if err := e.buildRequest(); err != nil {
		return err
	}
	if err := e.startHosts(); err != nil {
		return err
	}
	e.buildCells()
	fmt.Printf("%d cells ready, %d perf cores: server %d threads, client %d threads\n",
		countStatus(e.cells, "ok"), e.perf, e.S, e.K)

	// Reports are written on any exit, so an interrupted run keeps its measured rounds.
	defer func() {
		if werr := e.writeReports(err != nil); werr != nil && err == nil {
			err = werr
		}
	}()
	for r := 1; r <= o.rounds; r++ {
		if err = e.round(r); err != nil {
			return err
		}
	}
	return nil
}

func (e *env) cleanup() {
	for i := len(e.procs) - 1; i >= 0; i-- {
		e.procs[i].stop()
	}
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func countStatus(cells []*cell, status string) int {
	n := 0
	for _, c := range cells {
		if c.status == status {
			n++
		}
	}
	return n
}

// tail keeps the last n lines of build or tool output, for error messages.
func tail(out []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
