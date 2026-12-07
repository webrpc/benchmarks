package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/webrpc/benchmarks/internal/summary"
	"github.com/webrpc/benchmarks/loadgen"
)

const runnerPath = "web/runner.mjs"

// browserRun is one web/runner.mjs result (camelCase, from the runner) plus the fields the bench adds (snake_case).
type browserRun struct {
	OK                  bool     `json:"ok"`
	Failures            []string `json:"failures,omitempty"`
	Chromium            string   `json:"chromium,omitempty"`
	CrossOriginIsolated bool     `json:"crossOriginIsolated"`
	Tabs                int      `json:"tabs,omitempty"`
	Calls               int64    `json:"calls,omitempty"`
	Errors              int64    `json:"errors"`
	Late                int64    `json:"late,omitempty"`
	CallsPerSec         float64  `json:"callsPerSec,omitempty"`
	TargetRate          float64  `json:"targetRate,omitempty"`
	Scheduled           int64    `json:"scheduled,omitempty"`
	Completed           int64    `json:"completed,omitempty"`
	TimedOut            int64    `json:"timedOut,omitempty"`
	P50Ms               float64  `json:"p50Ms,omitempty"`
	P90Ms               float64  `json:"p90Ms,omitempty"`
	P99Ms               float64  `json:"p99Ms,omitempty"`
	MaxMs               float64  `json:"maxMs,omitempty"`
	AchievedRate        float64  `json:"achievedRate,omitempty"`
	DispatchLagP99Ms    float64  `json:"dispatchLagP99Ms,omitempty"`
	LastError           string   `json:"lastError,omitempty"`

	URL               string   `json:"url,omitempty"`
	Contender         string   `json:"contender,omitempty"`
	Transport         string   `json:"transport,omitempty"`
	Mode              string   `json:"mode,omitempty"`
	Phase             string   `json:"phase,omitempty"`
	Round             int      `json:"round,omitempty"`
	Retries           int      `json:"retries,omitempty"`
	ServerCPUs        float64  `json:"server_cpu_s,omitempty"`
	ServerCPUUSPerReq float64  `json:"server_cpu_us_per_req,omitempty"`
	Flags             []string `json:"flags,omitempty"`
}

// bcell collects every browser round of one contender on one transport.
type bcell struct {
	maxRPS, srvUS                   []float64
	p50, p90, p99, achieved, lagP99 []float64
	errors                          int64
	rateFlagged                     bool
	flaggedRounds                   int
	reasons                         []string
}

func (e *env) bcell(tp, c string) *bcell {
	k := tp + "|" + c
	if e.bcells[k] == nil {
		e.bcells[k] = &bcell{}
	}
	return e.bcells[k]
}

// checkBrowserPrereqs fails fast, before any server starts, when the browser phase cannot run.
func (e *env) checkBrowserPrereqs() error {
	if _, err := exec.LookPath("node"); err != nil {
		return fmt.Errorf("browser phase needs node on PATH (or run with -browser=false)")
	}
	for _, f := range []string{runnerPath, filepath.Join(e.o.webDist, "bench.html"), filepath.Join(e.o.webDist, "sizes.json"), "web/node_modules/playwright"} {
		if _, err := os.Stat(f); err != nil {
			return fmt.Errorf("browser phase: %s missing: run `pnpm -C web install && pnpm -C web build`, then `pnpm -C web exec playwright install chromium` (or run with -browser=false)", f)
		}
	}
	return nil
}

func (s *session) pageURL(c string) string {
	scheme := "http"
	if s.tp == loadgen.H2TLS {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/bench/bench.html?client=%s", scheme, s.addr(c), c)
}

// browserOnce runs web/runner.mjs once. The runner prints its JSON even when it exits 1, so that is parsed first.
func (s *session) browserOnce(url, mode string, d time.Duration, rate int, out string) (browserRun, error) {
	e := s.e
	args := []string{runnerPath, "--url", url, "--mode", mode, "--duration-ms", strconv.Itoa(int(d.Milliseconds())),
		"--concurrency", strconv.Itoa(e.o.browserConcurrency), "--tabs", strconv.Itoa(e.o.browserTabs), "--warmup-calls", "200"}
	if rate > 0 {
		args = append(args, "--rate", strconv.Itoa(rate))
	}
	if out != "" {
		args = append(args, "--out", out)
	}
	cmd := exec.CommandContext(e.ctx, "node", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	var pids []int
	if mode != "codec" {
		pids = s.pidsFor(url)
	}
	before := serverCPU(pids)
	b, err := cmd.Output()
	cpu := serverCPU(pids) - before
	var r browserRun
	if jerr := json.Unmarshal(b, &r); jerr != nil {
		return r, fmt.Errorf("runner %s: bad output %q: %v %s", url, b, jerr, stderr.String())
	}
	r.URL, r.Mode, r.Transport, r.ServerCPUs = url, mode, s.tp, cpu
	if n := r.Calls + r.Completed; n > 0 {
		r.ServerCPUUSPerReq = cpu * 1e6 / float64(n)
	}
	if err != nil || !r.OK {
		return r, fmt.Errorf("runner %s %s failed: %s %s", url, mode, strings.Join(r.Failures, "; "), stderr.String())
	}
	e.noteChromium(r.Chromium)
	return r, nil
}

// pidsFor maps a page URL back to the contender's server processes.
func (s *session) pidsFor(url string) []int {
	_, q, _ := strings.Cut(url, "client=")
	if q == "" {
		return nil
	}
	return s.pids(q)
}

// browserRound retries once, like the Go rounds, and then fails the run.
func (s *session) browserRound(c, mode string, d time.Duration, rate int, out string) (browserRun, error) {
	var r browserRun
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		r, err = s.browserOnce(s.pageURL(c), mode, d, rate, out)
		r.Contender, r.Retries = c, attempt
		if err == nil {
			return r, nil
		}
		if s.e.ctx.Err() != nil {
			return r, s.e.ctx.Err()
		}
		log.Printf("browser %s %s %s attempt %d failed: %v", c, s.tp, mode, attempt+1, err)
	}
	return r, err
}

func (e *env) saveBrowser(phase, tp string, round int, r browserRun) error {
	r.Phase, r.Round = phase, round
	b, _ := json.Marshal(r)
	key := "browser-" + phase + tp
	f := e.rawFiles[key]
	if f == nil {
		var err error
		f, err = os.Create(filepath.Join(e.runDir, "raw", "browser-"+phase+"-"+tp+".jsonl"))
		if err != nil {
			return err
		}
		e.rawFiles[key] = f
	}
	_, err := fmt.Fprintf(f, "%s\n", b)
	return err
}

// browserPreflight runs every contender once in Chromium: isolation, fixture equality and the Envoy path fail early.
// The first session also runs the codec benchmark once.
func (e *env) browserPreflight(s *session, contenders []string) error {
	for _, c := range contenders {
		r, err := s.browserRound(c, "max", 500*time.Millisecond, 0, "")
		if err != nil {
			return fmt.Errorf("browser preflight %s %s: %w", c, s.tp, err)
		}
		if err := e.saveBrowser("check", s.tp, 1, r); err != nil {
			return err
		}
	}
	if e.codecDone {
		return nil
	}
	e.codecDone = true
	log.Printf("browser codec run")
	r, err := s.browserOnce(strings.Replace(s.pageURL(contenders[0]), "client="+contenders[0], "codec=1", 1), "codec", 0, 0,
		filepath.Join(e.runDir, "browser-codec.json"))
	if err != nil {
		return fmt.Errorf("browser codec: %w", err)
	}
	return e.saveBrowser("codec", s.tp, 1, r)
}

func (e *env) browserMaxPhase(s *session, contenders []string) error {
	for r := 1; r <= e.o.rounds; r++ {
		for _, c := range shuffled(e.rng, contenders) {
			log.Printf("%s browser max round %d/%d %s", s.tp, r, e.o.rounds, c)
			res, err := s.browserRound(c, "max", e.o.duration, 0, "")
			if err != nil {
				return err
			}
			k := e.bcell(s.tp, c)
			k.maxRPS = append(k.maxRPS, res.CallsPerSec)
			k.srvUS = append(k.srvUS, res.ServerCPUUSPerReq)
			k.errors += res.Errors
			log.Printf("%s browser max %s: %.0f req/s, server %.1f µs/req", s.tp, c, res.CallsPerSec, res.ServerCPUUSPerReq)
			if err := e.saveBrowser("max", s.tp, r, res); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *env) browserRatePhase(s *session, contenders []string, rate int) error {
	log.Printf("== %s browser rate %d", s.tp, rate)
	for r := 1; r <= e.o.rounds; r++ {
		for _, c := range shuffled(e.rng, contenders) {
			log.Printf("%s browser rate round %d/%d %s", s.tp, r, e.o.rounds, c)
			out := filepath.Join(e.runDir, "raw", fmt.Sprintf("browser-latencies-%s-%s-r%d.json", s.tp, c, r))
			res, err := s.browserRound(c, "rate", e.o.duration, rate, out)
			if err != nil {
				return err
			}
			res.Round = r
			if res.AchievedRate < summary.BrowserMinAchieved*float64(rate) {
				res.Flags = append(res.Flags, fmt.Sprintf("achieved %.0f req/s, %.1f%% of the %d target", res.AchievedRate, res.AchievedRate/float64(rate)*100, rate))
			}
			if res.DispatchLagP99Ms > summary.BrowserMaxDispatchLagMs {
				res.Flags = append(res.Flags, fmt.Sprintf("dispatch lag p99 %.2f ms > %.0f ms", res.DispatchLagP99Ms, summary.BrowserMaxDispatchLagMs))
			}
			k := e.bcell(s.tp, c)
			k.p50 = append(k.p50, res.P50Ms)
			k.p90 = append(k.p90, res.P90Ms)
			k.p99 = append(k.p99, res.P99Ms)
			k.achieved = append(k.achieved, res.AchievedRate)
			k.lagP99 = append(k.lagP99, res.DispatchLagP99Ms)
			k.errors += res.Errors + res.TimedOut
			if len(res.Flags) > 0 {
				k.rateFlagged = true
				k.flaggedRounds++
				for _, f := range res.Flags {
					k.reasons = append(k.reasons, fmt.Sprintf("rate round %d: %s", r, f))
				}
			}
			if err := e.saveBrowser("rate", s.tp, r, res); err != nil {
				return err
			}
		}
	}
	return nil
}

// browserRate is 50% of the lowest median browser max across every contender and transport.
func (e *env) browserRate(transports, contenders []string) int {
	med := map[string][]float64{}
	for _, tp := range transports {
		for _, c := range contenders {
			med[tp] = append(med[tp], summary.Median(e.bcell(tp, c).maxRPS))
		}
	}
	return summary.CommonRate(med)
}

func (e *env) noteChromium(v string) {
	if v == "" || e.chromium != "" {
		return
	}
	e.chromium = v
	p := filepath.Join(e.runDir, "meta.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	m := map[string]any{}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	m["chromium_version"] = v
	out, _ := json.MarshalIndent(m, "", "  ")
	os.WriteFile(p, out, 0o644)
}

func (e *env) browserSummary(transports, contenders []string, rate int) *summary.Browser {
	b := &summary.Browser{Chromium: e.chromium, Tabs: e.o.browserTabs, Concurrency: e.o.browserConcurrency, Rate: rate}
	for _, tp := range []string{loadgen.HTTP1, loadgen.H2TLS} {
		if !contains(transports, tp) {
			continue
		}
		for _, c := range contenders {
			k := e.bcell(tp, c)
			maxS := summary.NewStat(k.maxRPS)
			rt := func(v []float64) summary.Stat {
				st := summary.NewStat(v)
				st.Flagged = st.Flagged || k.rateFlagged
				return st
			}
			util := 0.0
			if maxS.Median > 0 {
				util = float64(rate) / maxS.Median
			}
			b.Results = append(b.Results, summary.BrowserResult{
				Contender: c, Transport: tp, MaxRPS: maxS, P50ms: rt(k.p50), P90ms: rt(k.p90), P99ms: rt(k.p99),
				AchievedRPS: rt(k.achieved), DispatchLagP99ms: rt(k.lagP99), ServerCPUUSPerReq: summary.NewStat(k.srvUS),
				Utilization: util, Errors: k.errors, FlaggedRounds: k.flaggedRounds, FlagReasons: k.reasons,
			})
		}
	}
	b.Codec = e.codecOps()
	b.Bundles = e.bundles(contenders)
	return b
}

func (e *env) codecOps() []summary.CodecOp {
	raw, err := os.ReadFile(filepath.Join(e.runDir, "browser-codec.json"))
	if err != nil {
		return nil
	}
	var c struct {
		Ops map[string]struct {
			Encode struct {
				MedianUs float64 `json:"medianUs"`
			} `json:"encode"`
			Decode struct {
				MedianUs float64 `json:"medianUs"`
			} `json:"decode"`
			DecodeReturns string `json:"decodeReturns"`
		} `json:"ops"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	var out []summary.CodecOp
	for _, n := range sortedOps(c.Ops) {
		o := c.Ops[n]
		out = append(out, summary.CodecOp{Name: n, EncodeUS: o.Encode.MedianUs, DecodeUS: o.Decode.MedianUs, DecodeReturns: o.DecodeReturns})
	}
	return out
}

func sortedOps[V any](m map[string]V) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

func (e *env) bundles(contenders []string) []summary.BundleSize {
	raw, err := os.ReadFile(filepath.Join(e.runDir, "sizes.json"))
	if err != nil {
		return nil
	}
	var sz struct {
		Contenders map[string]struct {
			Client struct {
				GzipBytes int64 `json:"gzipBytes"`
			} `json:"client"`
			ShippedGzipBytes int64 `json:"shippedGzipBytes"`
		} `json:"contenders"`
	}
	if json.Unmarshal(raw, &sz) != nil {
		return nil
	}
	var out []summary.BundleSize
	for _, c := range contenders {
		if v, ok := sz.Contenders[c]; ok {
			out = append(out, summary.BundleSize{Contender: c, ShippedGzipBytes: v.ShippedGzipBytes, ClientGzipBytes: v.Client.GzipBytes})
		}
	}
	return out
}
