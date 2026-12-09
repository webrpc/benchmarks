// Command bench builds and starts every server, drives loadgen against them and writes results/<run>/.
// stdout carries one line, the run directory; everything else is logged to stderr.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/webrpc/benchmarks/internal/certgen"
	"github.com/webrpc/benchmarks/internal/proccpu"
	"github.com/webrpc/benchmarks/internal/summary"
	"github.com/webrpc/benchmarks/loadgen"
)

const (
	grpcBackendAddr = "127.0.0.1:19090"
	envoyHTTP1Addr  = "127.0.0.1:18080"
	envoyH2TLSAddr  = "127.0.0.1:18443"
	envoyAdminAddr  = "127.0.0.1:19901"
	staticAddr      = "127.0.0.1:19091" // serves web/dist for the Envoy same-origin bench page
	basePort        = 18100
	readyTimeout    = 20 * time.Second
)

var allContenders = []string{"webrpc-jsonv1", "webrpc-jsonv2", "webrpc-sonic", "rest", "grpc-gateway", "grpc-web",
	"connect-json", "connect-proto", "connect-grpcweb", "twirp-json", "twirp-proto"}

type opts struct {
	rounds                 int
	duration, warmup       time.Duration
	concurrency, conns     int
	webDist                string
	browser                bool
	skipGRPCWeb            bool
	maxSendLagMs           float64
	maxDispatchLagMs       float64
	browserTabs            int
	browserConcurrency     int
	contenders, transports string
	quick                  bool
	out                    string
	seed                   int64
}

// proc is a child process with a watcher, so a crash is noticed instead of timing out later.
type proc struct {
	name string
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *proc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *proc) kill() {
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	<-p.done
}

// cell collects every round of one contender on one transport.
type cell struct {
	maxRPS, maxLG, maxSrv      []float64
	maxSrvUS, rateSrvUS        []float64
	rateLG, rateSrv            []float64
	rateRounds                 []rateRound
	errors                     int64
	maxFlagged                 bool
	flaggedRounds, retries     int
	reasons                    []string
	reqBytes, respBytes, gzipB int64
}

// rateRound is one paced round; a flagged round stays in the raw data but not in the latency medians.
type rateRound struct {
	p50, p90, p99, achieved, lag float64
	flagged                      bool
}

type env struct {
	o         opts
	ctx       context.Context
	rng       *rand.Rand
	pinned    bool
	envoy     string // path or ""
	runDir    string
	rawFiles  map[string]*os.File
	globals   []*proc // grpc backend and Envoy live for the whole run
	cells     map[string]*cell
	bcells    map[string]*bcell
	chromium  string
	codecDone bool
}

var summarizeDir string

func main() {
	var o opts
	flag.IntVar(&o.rounds, "rounds", 10, "measurement rounds per mode")
	flag.DurationVar(&o.duration, "duration", 10*time.Second, "length of each measured run")
	flag.DurationVar(&o.warmup, "warmup", 10*time.Second, "warmup per contender")
	flag.IntVar(&o.concurrency, "concurrency", 64, "calls in flight; on http1 the ones above -conns queue for a connection, as in Chrome")
	flag.IntVar(&o.conns, "conns", loadgen.ChromeConnsPerHost, "http1 connections per host (Chrome: 6); h2tls always uses 1")
	flag.StringVar(&o.webDist, "web-dist", "web/dist", "directory Envoy serves under /bench/ (same-origin bench page)")
	flag.BoolVar(&o.browser, "browser", true, "run the headless Chromium phase (needs node, pnpm -C web build, Playwright Chromium)")
	flag.IntVar(&o.browserTabs, "browser-tabs", 1, "Chromium tabs sharing the browser load")
	flag.IntVar(&o.browserConcurrency, "browser-concurrency", 6, "calls in flight in the browser, shared over the tabs (6: a realistic page)")
	flag.BoolVar(&o.skipGRPCWeb, "skip-grpc-web", false, "skip the gRPC-Web contender instead of failing when Envoy is missing")
	flag.Float64Var(&o.maxSendLagMs, "max-send-lag-ms", loadgen.DefaultMaxSendLagMs, "Go track: flag a paced round whose send lag p99 exceeds this")
	flag.Float64Var(&o.maxDispatchLagMs, "max-dispatch-lag-ms", 10, "browser track: flag a paced round whose dispatch lag p99 exceeds this")
	flag.StringVar(&o.contenders, "contenders", strings.Join(allContenders, ","), "comma-separated contenders")
	flag.StringVar(&o.transports, "transports", "http1,h2tls", "comma-separated transports")
	flag.BoolVar(&o.quick, "quick", false, "1 round x 5s, 2s warmup")
	flag.StringVar(&o.out, "out", "results", "results root directory")
	flag.Int64Var(&o.seed, "seed", time.Now().UnixNano(), "seed of the contender and transport order shuffles (default: time-based)")
	flag.StringVar(&summarizeDir, "summarize", "", "rebuild summary.json from this run dir's raw/*.jsonl (e.g. after an interrupted run); runs no servers")
	flag.Parse()
	if o.quick {
		o.rounds, o.duration, o.warmup = 1, 5*time.Second, 2*time.Second
	}
	if summarizeDir != "" {
		if err := summarizeRun(summarizeDir); err != nil {
			log.Fatalf("summarize: %v", err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	e := &env{o: o, ctx: ctx, rng: rand.New(rand.NewSource(o.seed)), rawFiles: map[string]*os.File{}, cells: map[string]*cell{}, bcells: map[string]*bcell{}}
	err := e.run()
	e.cleanup()
	if err != nil {
		log.Printf("bench FAILED: %v", err)
		os.Exit(1)
	}
}

func (e *env) cleanup() {
	for _, p := range e.globals {
		p.kill()
	}
	e.globals = nil
	for _, f := range e.rawFiles {
		f.Close()
	}
}

// shuffled returns a shuffled copy of in; the same seed gives the same sequence of orders.
func shuffled(rng *rand.Rand, in []string) []string {
	out := append([]string(nil), in...)
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func sh(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// dirty reports uncommitted changes, ignoring earlier results/ runs.
func dirty() bool {
	return sh("git", "status", "--porcelain", "--", ".", ":(exclude)results") != ""
}

func goModVersion(path string) string {
	v := sh("go", "list", "-m", "-f", "{{.Version}}", path)
	if v == "" {
		return "unknown"
	}
	return v
}

// checkPortsFree fails fast when something already listens on a port the run needs.
func checkPortsFree(addrs []string) error {
	for _, a := range addrs {
		l, err := net.Listen("tcp", a)
		if err != nil {
			return fmt.Errorf("port %s is busy (stale bench or server process?): %w", a, err)
		}
		l.Close()
	}
	return nil
}

func (e *env) neededAddrs(contenders []string) []string {
	var addrs []string
	servers := map[string]bool{}
	for _, c := range contenders {
		if c == "grpc-web" {
			addrs = append(addrs, grpcBackendAddr, envoyHTTP1Addr, envoyH2TLSAddr, envoyAdminAddr, staticAddr)
			continue
		}
		if s := serverOf(c); !servers[s] {
			servers[s] = true
			addrs = append(addrs, "127.0.0.1:"+strconv.Itoa(basePort+len(servers)-1))
		}
	}
	return addrs
}

func (e *env) run() error {
	var contenders, skipped []string
	e.envoy, _ = exec.LookPath("envoy")
	for _, c := range strings.Split(e.o.contenders, ",") {
		if c == "grpc-web" && e.o.skipGRPCWeb {
			skipped = append(skipped, "grpc-web (-skip-grpc-web)")
			continue
		}
		if c == "grpc-web" && e.envoy == "" {
			return fmt.Errorf("envoy is not on PATH: install it, or pass -skip-grpc-web to leave gRPC-Web out")
		}
		contenders = append(contenders, c)
	}
	if len(contenders) == 0 {
		return fmt.Errorf("no contenders")
	}
	if err := checkPortsFree(e.neededAddrs(contenders)); err != nil {
		return err
	}
	if e.o.browser {
		if err := e.checkBrowserPrereqs(); err != nil {
			return err
		}
	}
	if _, err := exec.LookPath("taskset"); err == nil && runtime.GOOS == "linux" {
		e.pinned = true
	}
	transports := shuffled(e.rng, strings.Split(e.o.transports, ","))

	// Build everything once.
	if err := os.MkdirAll("bin", 0o755); err != nil {
		return err
	}
	if _, err := os.Stat("certs/cert.pem"); err != nil {
		if err := os.MkdirAll("certs", 0o755); err != nil {
			return err
		}
		if err := certgen.Write("certs/cert.pem", "certs/key.pem"); err != nil {
			return err
		}
	}
	log.Print("building")
	for _, c := range []string{"webrpc-jsonv1", "webrpc-jsonv2", "webrpc-sonic", "rest", "grpc-gateway", "grpc", "connect", "twirp", "static"} {
		if out, err := exec.Command("go", "build", "-o", "bin/"+c, "./servers/"+c).CombinedOutput(); err != nil {
			return fmt.Errorf("build %s: %v\n%s", c, err, out)
		}
	}
	if out, err := exec.Command("go", "build", "-o", "bin/loadgen", "./cmd/loadgen").CombinedOutput(); err != nil {
		return fmt.Errorf("build loadgen: %v\n%s", err, out)
	}

	webrpcVer := goModVersion("github.com/webrpc/webrpc")
	now := time.Now().UTC()
	sha := sh("git", "rev-parse", "--short=7", "HEAD")
	if sha == "" {
		sha = "nogit"
	}
	if dirty() {
		sha += "-dirty"
	}
	e.runDir = filepath.Join(e.o.out, fmt.Sprintf("%s-%s-%s-%s-%s",
		now.Format("2006-01-02T150405Z"), sha, webrpcVer, runtime.GOOS, runtime.GOARCH))
	for _, d := range []string{"raw", "logs"} {
		if err := os.MkdirAll(filepath.Join(e.runDir, d), 0o755); err != nil {
			return err
		}
	}
	fmt.Println(e.runDir)
	log.Printf("results: %s (pinning: %v, seed: %d, transport order: %v)", e.runDir, e.pinned, e.o.seed, transports)

	if e.o.browser {
		if b, err := os.ReadFile(filepath.Join(e.o.webDist, "sizes.json")); err == nil {
			if err := os.WriteFile(filepath.Join(e.runDir, "sizes.json"), b, 0o644); err != nil {
				return err
			}
		}
	}
	cpu := cpuModel()
	if err := e.writeMeta(webrpcVer, cpu, skipped, contenders, transports, now); err != nil {
		return err
	}

	// Backend and Envoy live for the whole run; their readiness is a real call per transport.
	for _, c := range contenders {
		if c != "grpc-web" {
			continue
		}
		p, err := e.start("grpc", "bin/grpc", "-addr", grpcBackendAddr)
		if err != nil {
			return err
		}
		e.globals = append(e.globals, p)
		p, err = e.start("static", "bin/static", "-addr", staticAddr, "-static", e.o.webDist)
		if err != nil {
			return err
		}
		e.globals = append(e.globals, p)
		p, err = e.startEnvoy()
		if err != nil {
			return err
		}
		e.globals = append(e.globals, p)
	}

	// Phase 1: max throughput per transport. The latency rate needs all of it, so servers restart for phase 2.
	for _, tp := range transports {
		err := e.withServers(tp, contenders, func(s *session) error {
			if err := s.preflight(contenders, e); err != nil {
				return err
			}
			if e.o.browser {
				if err := e.browserPreflight(s, contenders); err != nil {
					return err
				}
			}
			log.Printf("== %s max: warmup %s", tp, e.o.warmup)
			for _, c := range contenders {
				if _, err := s.round(c, "max", e.o.warmup, 0, "", 0); err != nil {
					return err
				}
			}
			for r := 1; r <= e.o.rounds; r++ {
				for _, c := range shuffled(e.rng, contenders) {
					log.Printf("%s max round %d/%d %s", tp, r, e.o.rounds, c)
					res, err := s.round(c, "max", e.o.duration, 0, "max", r)
					if err != nil {
						return err
					}
					res.Round = r
					e.recordMax(tp, c, res)
					if err := e.save("max", tp, r, res); err != nil {
						return err
					}
				}
			}
			if e.o.browser {
				if err := e.browserMaxPhase(s, contenders); err != nil {
					return err
				}
			}
			for _, c := range contenders {
				sz, err := s.round(c, "size", 0, 0, "size", 1)
				if err != nil {
					return err
				}
				k := e.cell(tp, c)
				k.reqBytes, k.respBytes, k.gzipB = sz.ReqBytes, sz.RespBytes, sz.GzipBytes
				if err := e.save("size", tp, 1, sz); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	medians := map[string][]float64{}
	for _, tp := range transports {
		for _, c := range contenders {
			medians[tp] = append(medians[tp], summary.Median(e.cell(tp, c).maxRPS))
		}
	}
	rate := summary.CommonRate(medians)
	log.Printf("latency rate = %d req/s (50%% of the lowest median max across all contenders and transports)", rate)

	brate := 0
	if e.o.browser {
		brate = e.browserRate(transports, contenders)
		log.Printf("browser rate = %d req/s (50%% of the lowest median browser max across all contenders and transports)", brate)
	}

	// Phase 2: open-loop latency at the one common rate.
	for _, tp := range transports {
		err := e.withServers(tp, contenders, func(s *session) error {
			log.Printf("== %s rate %d: warmup %s", tp, rate, e.o.warmup)
			for _, c := range contenders {
				if _, err := s.round(c, "max", e.o.warmup, 0, "", 0); err != nil {
					return err
				}
			}
			for r := 1; r <= e.o.rounds; r++ {
				for _, c := range shuffled(e.rng, contenders) {
					log.Printf("%s rate round %d/%d %s", tp, r, e.o.rounds, c)
					res, err := s.round(c, "rate", e.o.duration, rate, "rate", r)
					if err != nil {
						return err
					}
					res.Round = r
					e.recordRate(tp, c, res)
					if err := e.save("rate", tp, r, res); err != nil {
						return err
					}
				}
			}
			if e.o.browser {
				return e.browserRatePhase(s, contenders, brate)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	s := e.buildSummary(now.Format("2006-01-02"), cpu, runtime.GOOS+"/"+runtime.GOARCH, skipped, contenders, transports, rate, brate)
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(filepath.Join(e.runDir, "summary.json"), b, 0o644); err != nil {
		return err
	}
	for _, r := range s.Results {
		for name, st := range map[string]summary.Stat{"e2e_rps": r.E2ERPS, "p99_ms": r.P99ms} {
			if st.Flagged {
				log.Printf("WARNING: flagged %s %s %s (spread %.0f%%)", r.Contender, r.Transport, name, st.Spread*100)
			}
		}
		for _, why := range r.FlagReasons {
			log.Printf("WARNING: %s %s: %s", r.Contender, r.Transport, why)
		}
	}
	log.Printf("done: %s", filepath.Join(e.runDir, "summary.json"))
	return nil
}

// buildSummary is shared by the live run and -summarize so both produce the same summary.json.
func (e *env) buildSummary(date, cpu, arch string, skipped, contenders, transports []string, rate, brate int) summary.Summary {
	s := summary.Summary{
		Date: date, Machine: cpu, Arch: arch,
		Rounds: e.o.rounds, DurationS: e.o.duration.Seconds(), Concurrency: e.o.concurrency,
		Rate: rate, Seed: e.o.seed, Skipped: skipped, Results: e.results(transports, contenders, rate),
		Conns:       map[string]int{loadgen.HTTP1: e.o.conns, loadgen.H2TLS: 1},
		Compression: "gzip: every server runs its gzip wrapper (Envoy: gzip compressor), every client sends Accept-Encoding: gzip; Connect/gRPC compressors off",
		Preliminary: e.o.rounds < summary.MinRounds,
	}
	if contains(contenders, "grpc-web") {
		s.ContenderNotes = map[string]string{"grpc-web": "driven by the connect-go gRPC-Web client through Envoy to a grpc-go server, not by the official grpc-web browser client"}
	}
	if e.o.browser {
		s.Browser = e.browserSummary(transports, contenders, brate)
	}
	s.Charts = buildCharts(s)
	return s
}

func (e *env) cell(tp, c string) *cell {
	k := tp + "|" + c
	if e.cells[k] == nil {
		e.cells[k] = &cell{}
	}
	return e.cells[k]
}

func cores(cpuS, durS float64) float64 {
	if durS <= 0 {
		return 0
	}
	return cpuS / durS
}

// window is the real length of the timed window; cores divide CPU time by it.
func window(r loadgen.Result) float64 {
	if r.ElapsedS > 0 {
		return r.ElapsedS
	}
	return r.DurationS
}

// flag records why a round is not clean: a failed round check or a retried round.
func (e *env) flag(k *cell, r loadgen.Result) bool {
	bad := false
	if r.Retries > 0 {
		k.retries++
		bad = true
		k.reasons = append(k.reasons, fmt.Sprintf("%s round %d: retried (an earlier attempt failed the error budget; see raw/)", r.Mode, r.Round))
	}
	for _, f := range r.Flags {
		bad = true
		k.reasons = append(k.reasons, fmt.Sprintf("%s round %d: %s", r.Mode, r.Round, f))
	}
	if bad {
		k.flaggedRounds++
	}
	return bad
}

func (e *env) recordMax(tp, c string, r loadgen.Result) {
	k := e.cell(tp, c)
	log.Printf("%s max %s: %.0f req/s, loadgen %.2f cores, server %.2f cores, server %.1f µs/req", tp, c, r.RPS,
		cores(r.LoadgenCPUs, window(r)), cores(r.ServerCPUs, window(r)), r.ServerCPUUSPerReq)
	k.maxSrvUS = append(k.maxSrvUS, r.ServerCPUUSPerReq)
	k.maxRPS = append(k.maxRPS, r.RPS)
	k.maxLG = append(k.maxLG, cores(r.LoadgenCPUs, window(r)))
	k.maxSrv = append(k.maxSrv, cores(r.ServerCPUs, window(r)))
	k.errors += r.Errors
	if e.flag(k, r) {
		k.maxFlagged = true
	}
}

func (e *env) recordRate(tp, c string, r loadgen.Result) {
	k := e.cell(tp, c)
	k.rateLG = append(k.rateLG, cores(r.LoadgenCPUs, window(r)))
	k.rateSrv = append(k.rateSrv, cores(r.ServerCPUs, window(r)))
	k.rateSrvUS = append(k.rateSrvUS, r.ServerCPUUSPerReq)
	k.errors += r.Errors
	k.rateRounds = append(k.rateRounds, rateRound{r.P50ms, r.P90ms, r.P99ms, r.AchievedRPS, r.SendLagP99ms, e.flag(k, r)})
}

func (e *env) results(transports, contenders []string, rateRPS int) []summary.Result {
	var out []summary.Result
	for _, tp := range []string{loadgen.HTTP1, loadgen.H2TLS} {
		if !contains(transports, tp) {
			continue
		}
		for _, c := range contenders {
			k := e.cell(tp, c)
			// Latency medians come from the clean rounds only; every round stays in raw/.
			kept := func(get func(rateRound) float64, all bool) summary.Stat {
				var v []float64
				for _, rr := range k.rateRounds {
					if all || !rr.flagged {
						v = append(v, get(rr))
					}
				}
				return summary.NewStat(v)
			}
			total, clean := len(k.rateRounds), 0
			for _, rr := range k.rateRounds {
				if !rr.flagged {
					clean++
				}
			}
			e2e := summary.NewStat(k.maxRPS)
			e2e.Flagged = e2e.Flagged || k.maxFlagged
			lg, srv := summary.Median(k.maxLG), summary.Median(k.maxSrv)
			reasons := k.reasons
			bound := len(k.maxLG) > 0 && lg >= srv
			if bound {
				e2e.Flagged = true
				reasons = append(reasons, fmt.Sprintf("client bound: loadgen used %.2f cores, server %.2f; max req/s may be the client's limit", lg, srv))
			}
			srvUS := summary.NewStat(k.maxSrvUS)
			srvUS.Flagged = srvUS.Flagged || k.maxFlagged
			rateUS := summary.NewStat(k.rateSrvUS)
			util := 0.0
			if e2e.Median > 0 {
				util = float64(rateRPS) / e2e.Median
			}
			out = append(out, summary.Result{
				Contender: c, Transport: tp, E2ERPS: e2e,
				ClientBound: bound, ServerCPUUSPerReq: srvUS, RateServerCPUUSPerReq: rateUS, Utilization: util,
				P50ms: kept(func(r rateRound) float64 { return r.p50 }, false), P90ms: kept(func(r rateRound) float64 { return r.p90 }, false),
				P99ms:       kept(func(r rateRound) float64 { return r.p99 }, false),
				AchievedRPS: kept(func(r rateRound) float64 { return r.achieved }, true), SendLagP99ms: kept(func(r rateRound) float64 { return r.lag }, true),
				Retries: k.retries, LatencyRounds: total, LatencyRoundsKept: clean, LatencyDropped: clean*2 < total,
				MaxLoadgenCores: lg, MaxServerCores: srv,
				RateLoadgenCores: summary.Median(k.rateLG), RateServerCores: summary.Median(k.rateSrv),
				Errors: k.errors, FlaggedRounds: k.flaggedRounds, FlagReasons: reasons,
				ReqBytes: k.reqBytes, RespBytes: k.respBytes, GzipBytes: k.gzipB,
			})
		}
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func (e *env) save(phase, tp string, round int, r loadgen.Result) error {
	r.Phase, r.Round = phase, round
	b, _ := json.Marshal(r)
	f := e.rawFiles[phase+tp]
	if f == nil {
		var err error
		f, err = os.Create(filepath.Join(e.runDir, "raw", phase+"-"+tp+".jsonl"))
		if err != nil {
			return err
		}
		e.rawFiles[phase+tp] = f
	}
	_, err := fmt.Fprintf(f, "%s\n", b)
	return err
}

// serverOf names the binary that answers contender c; Connect and Twirp contenders share one server each.
func serverOf(c string) string {
	switch {
	case strings.HasPrefix(c, "connect-"):
		return "connect"
	case strings.HasPrefix(c, "twirp-"):
		return "twirp"
	}
	return c
}

// session is the set of servers running for one transport.
type session struct {
	e     *env
	tp    string
	addrs map[string]string // server name -> address
	procs map[string]*proc  // server name -> process
}

func (e *env) withServers(tp string, contenders []string, fn func(*session) error) error {
	log.Printf("== transport %s: starting servers", tp)
	s := &session{e: e, tp: tp, addrs: map[string]string{}, procs: map[string]*proc{}}
	defer func() {
		for _, p := range s.procs {
			p.kill()
		}
	}()
	for _, c := range contenders {
		if c == "grpc-web" {
			continue
		}
		srv := serverOf(c)
		if _, ok := s.addrs[srv]; ok {
			continue
		}
		a := "127.0.0.1:" + strconv.Itoa(basePort+len(s.addrs))
		p, err := e.start(srv+"-"+tp, "bin/"+srv, "-addr", a, "-transport", tp, "-gzip", "-static", e.o.webDist)
		if err != nil {
			return err
		}
		s.addrs[srv], s.procs[srv] = a, p
	}
	if err := s.ready(contenders); err != nil {
		return err
	}
	return fn(s)
}

func (s *session) addr(c string) string {
	if c == "grpc-web" {
		if s.tp == loadgen.H2TLS {
			return envoyH2TLSAddr
		}
		return envoyHTTP1Addr
	}
	return s.addrs[serverOf(c)]
}

// pids are the server processes that answer contender c.
func (s *session) pids(c string) []int {
	if c == "grpc-web" {
		var pids []int
		for _, p := range s.e.globals {
			if p.name != "static" { // idle file server: not part of the API cost
				pids = append(pids, p.cmd.Process.Pid)
			}
		}
		return pids
	}
	return []int{s.procs[serverOf(c)].cmd.Process.Pid}
}

// dead names the first server process that has exited, or "".
func (s *session) dead() string {
	for _, p := range s.e.globals {
		if p.exited() {
			return p.name
		}
	}
	for _, p := range s.procs {
		if p.exited() {
			return p.name
		}
	}
	return ""
}

// preflight checks once per contender that the decoded response equals the fixture and was gzipped on the wire.
func (s *session) preflight(contenders []string, e *env) error {
	for _, c := range contenders {
		r, err := s.once(c, "check", 0, 0)
		if err != nil {
			return fmt.Errorf("preflight %s %s: %w", c, s.tp, err)
		}
		if err := e.save("check", s.tp, 1, r); err != nil {
			return err
		}
	}
	return nil
}

// ready waits until a real fixture call succeeds for every contender, or a server dies, or the timeout hits.
func (s *session) ready(contenders []string) error {
	for _, c := range contenders {
		deadline := time.Now().Add(readyTimeout)
		for {
			if s.e.ctx.Err() != nil {
				return s.e.ctx.Err()
			}
			if d := s.dead(); d != "" {
				return fmt.Errorf("%s exited during startup (see %s/logs/%s.log)", d, s.e.runDir, d)
			}
			_, err := s.once(c, "size", 0, 0)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s %s not ready after %s: %v (see %s/logs)", c, s.tp, readyTimeout, err, s.e.runDir)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	return nil
}

// once runs loadgen one time and adds the CPU time of loadgen and of the servers that answered.
func (s *session) once(c, mode string, d time.Duration, rate int) (loadgen.Result, error) {
	e := s.e
	args := []string{"-target", c, "-transport", s.tp, "-mode", mode, "-addr", s.addr(c),
		"-duration", d.String(), "-concurrency", strconv.Itoa(e.o.concurrency), "-conns", strconv.Itoa(e.o.conns),
		"-max-send-lag-ms", strconv.FormatFloat(e.o.maxSendLagMs, 'f', -1, 64)}
	if mode == "max" || mode == "rate" {
		var ps []string
		for _, pid := range s.pids(c) {
			ps = append(ps, strconv.Itoa(pid))
		}
		args = append(args, "-server-pids", strings.Join(ps, ","))
	}
	if rate > 0 {
		args = append(args, "-rate", strconv.Itoa(rate))
	}
	name, full := "bin/loadgen", args
	env := os.Environ()
	if e.pinned {
		name, full = "taskset", append([]string{"-c", "2,3", "bin/loadgen"}, args...)
		// Go would otherwise size itself to all cores; the pinned loadgen has two.
		env = append(env, "GOMAXPROCS=2")
	}
	cmd := exec.CommandContext(e.ctx, name, full...)
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var r loadgen.Result
	if jerr := json.Unmarshal(out, &r); jerr != nil && err == nil {
		err = fmt.Errorf("bad loadgen output %q: %v", out, jerr)
	}
	// The loadgen samples its own and the servers' CPU over the timed window only, after priming.
	if r.Requests > 0 {
		r.ServerCPUUSPerReq = r.ServerCPUs * 1e6 / float64(r.Requests)
	}
	if err != nil {
		return r, fmt.Errorf("loadgen %s %s %s failed: %v %s", c, s.tp, mode, err, stderr.String())
	}
	return r, nil
}

// round runs one measurement and retries it once if the error rate exceeds the budget.
func (s *session) round(c, mode string, d time.Duration, rate int, phase string, round int) (loadgen.Result, error) {
	var r loadgen.Result
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		r, err = s.once(c, mode, d, rate)
		r.Retries, r.Attempt = attempt, attempt+1
		if err == nil && (mode == "size" || loadgen.ErrorRate(r) <= loadgen.ErrorBudget) {
			return r, nil
		}
		if s.e.ctx.Err() != nil {
			return r, s.e.ctx.Err()
		}
		if phase != "" { // a discarded attempt stays in the raw data
			r.Rejected = true
			if serr := s.e.save(phase, s.tp, round, r); serr != nil {
				return r, serr
			}
		}
		log.Printf("%s %s %s attempt %d failed: %d errors of %d, err=%v first=%q", c, s.tp, mode, attempt+1,
			r.Errors, r.Requests+r.Errors, err, r.FirstErr)
	}
	if err != nil {
		return r, err
	}
	return r, fmt.Errorf("%s %s %s: error rate %.3f%% exceeds %.1f%% after a retry, first: %s",
		c, s.tp, mode, loadgen.ErrorRate(r)*100, loadgen.ErrorBudget*100, r.FirstErr)
}

func (e *env) start(name, bin string, args ...string) (*proc, error) {
	env := os.Environ()
	full := append([]string{bin}, args...)
	if e.pinned {
		full = append([]string{"taskset", "-c", "0,1"}, full...)
		env = append(env, "GOMAXPROCS=2")
	}
	return e.spawn(name, full, env)
}

func (e *env) startEnvoy() (*proc, error) {
	args := []string{e.envoy, "-c", "envoy/envoy.yaml", "--log-level", "warn"}
	if e.pinned {
		// Same budget as a Go server: 2 CPUs. Unpinned, Envoy gets every core like the Go servers do.
		args = append([]string{"taskset", "-c", "0,1"}, append(args, "--concurrency", "2")...)
	}
	return e.spawn("envoy", args, os.Environ())
}

func (e *env) spawn(name string, args, env []string) (*proc, error) {
	logf, err := os.Create(filepath.Join(e.runDir, "logs", name+".log"))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	p := &proc{name: name, cmd: cmd, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		logf.Close()
		close(p.done)
	}()
	return p, nil
}

// serverCPU is the total CPU seconds (user + system, all threads) the processes have used so far.
func serverCPU(pids []int) float64 { return proccpu.Total(pids) }

func cpuModel() string {
	switch runtime.GOOS {
	case "darwin":
		return sh("sysctl", "-n", "machdep.cpu.brand_string")
	case "linux":
		if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
					return strings.TrimSpace(v)
				}
			}
		}
		for _, l := range strings.Split(sh("lscpu"), "\n") {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "Model name" {
				return strings.TrimSpace(v)
			}
		}
	}
	return "unknown"
}

func (e *env) writeMeta(webrpcVer, cpu string, skipped, contenders, transports []string, started time.Time) error {
	osName := sh("uname", "-sr")
	if runtime.GOOS == "darwin" {
		osName = "macOS " + sh("sw_vers", "-productVersion") + " (" + sh("uname", "-sr") + ")"
	}
	envoyVer := "absent"
	if e.envoy != "" {
		envoyVer = sh(e.envoy, "--version")
	}
	runner := os.Getenv("ImageOS")
	if v := os.Getenv("ImageVersion"); runner != "" && v != "" {
		runner += " " + v
	}
	if runner == "" {
		runner = "local"
	}
	sha := sh("git", "rev-parse", "HEAD")
	if dirty() {
		sha += "-dirty"
	}
	deps := map[string]string{}
	for _, m := range []string{
		"github.com/webrpc/webrpc", "github.com/bytedance/sonic", "google.golang.org/grpc",
		"github.com/grpc-ecosystem/grpc-gateway/v2", "google.golang.org/protobuf",
		"connectrpc.com/connect/v2", "github.com/twitchtv/twirp", "github.com/HdrHistogram/hdrhistogram-go",
	} {
		deps[m] = goModVersion(m)
	}
	meta := map[string]any{
		"runner": runner, "cpu_model": cpu, "cores": runtime.NumCPU(),
		"os": osName, "goos": runtime.GOOS, "goarch": runtime.GOARCH,
		"go_version": runtime.Version(), "envoy_version": envoyVer,
		"webrpc_gen_version": webrpcVer, "dependencies": deps, "git_sha": sha,
		"pinning": e.pinned, "skipped": skipped, "contenders": contenders,
		"rounds": e.o.rounds, "duration_s": e.o.duration.Seconds(),
		"warmup_s": e.o.warmup.Seconds(), "concurrency": e.o.concurrency, "conns": e.o.conns, "quick": e.o.quick,
		"compression": "http gzip on every contender", "browser": e.o.browser,
		"max_send_lag_ms": e.o.maxSendLagMs, "max_dispatch_lag_ms": e.o.maxDispatchLagMs, "min_achieved_share": loadgen.MinAchieved,
		"browser_tabs": e.o.browserTabs, "browser_concurrency": e.o.browserConcurrency,
		"seed": e.o.seed, "transport_order": transports,
		"started": started.Format(time.RFC3339),
	}
	if !e.pinned {
		meta["pinning_note"] = "no taskset (or not Linux): servers and loadgen share all cores"
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	return os.WriteFile(filepath.Join(e.runDir, "meta.json"), b, 0o644)
}
