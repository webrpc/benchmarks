package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/webrpc/benchmarks/matrix/go/hist"
)

// point is one in-flight value of one cell, aggregated over the rounds.
type point struct {
	W, C             int
	RPS              spread
	P50, P99         float64
	SrvUS, CliUS     float64
	SrvUtil, CliUtil float64
	Limit            string
	Errors           int64
}

type settings struct {
	Transport string `json:"transport"`
	Gzip      bool   `json:"gzip"`
}

type sweepOut struct {
	Inflight int     `json:"inflight"`
	RPS      spread  `json:"rps"`
	P50      float64 `json:"p50_ms"`
	P99      float64 `json:"p99_ms"`
}

type peakOut struct {
	Inflight    int     `json:"inflight"`
	Conns       int     `json:"conns"`
	RPS         spread  `json:"rps"`
	P50         float64 `json:"p50_ms"`
	P99         float64 `json:"p99_ms"`
	ServerCPUUS float64 `json:"server_cpu_us_per_req"`
	ClientCPUUS float64 `json:"client_cpu_us_per_req"`
	ServerUtil  float64 `json:"server_util"`
	ClientUtil  float64 `json:"client_util"`
	Limit       string  `json:"limit"`
}

type cellOut struct {
	Client        string     `json:"client"`
	Server        string     `json:"server"`
	Status        string     `json:"status"`
	Reason        string     `json:"reason"`
	Verified      bool       `json:"verified"`
	ByteIdentical bool       `json:"byte_identical"`
	ResponseBytes int        `json:"response_bytes"`
	Settings      settings   `json:"settings"`
	Errors        int64      `json:"errors"`
	FailedRuns    int        `json:"failed_runs,omitempty"`
	Peak          *peakOut   `json:"peak,omitempty"`
	Sweep         []sweepOut `json:"sweep,omitempty"`
}

type payloadOut struct {
	Posts int `json:"posts"`
	Bytes int `json:"bytes"`
}

type splitOut struct {
	PerfCores     int `json:"perf_cores"`
	ServerThreads int `json:"server_threads"`
	ClientThreads int `json:"client_threads"`
}

type matrixOut struct {
	Date          string     `json:"date"`
	Machine       string     `json:"machine"`
	WebrpcVersion string     `json:"webrpc_version"`
	Rounds        int        `json:"rounds"`
	WarmupS       float64    `json:"warmup_s"`
	DurationS     float64    `json:"duration_s"`
	Inflight      []int      `json:"inflight"`
	Payload       payloadOut `json:"payload"`
	CPUSplit      splitOut   `json:"cpu_split"`
	Servers       []string   `json:"servers"`
	Clients       []string   `json:"clients"`
	Cells         []cellOut  `json:"cells"`
	Partial       bool       `json:"partial,omitempty"`
}

// aggregate folds the runs of one in-flight value. Latency comes from the merged histogram,
// or from the median of the per-run percentiles when there is no histogram (browser).
func aggregate(runs []runOut, W, C int) point {
	var rps, p50s, p99s []float64
	var hs []hist.Hist
	var reqs, errs int64
	var srvCPU, cliCPU, srvCap, cliCap float64
	for _, r := range runs {
		rps = append(rps, r.rps)
		p50s = append(p50s, r.p50)
		p99s = append(p99s, r.p99)
		hs = append(hs, r.hist)
		reqs += r.requests
		errs += r.errors
		srvCPU += r.srvCPU
		cliCPU += r.cliCPU
		srvCap += r.window * float64(r.srvThreads)
		cliCap += r.cliWindow * float64(r.cliThreads)
	}
	p := point{W: W, C: C, RPS: summarize(rps), Errors: errs}
	if merged := mergeHists(hs...); len(merged) > 0 {
		p.P50, p.P99 = percentileMS(merged, 0.5), percentileMS(merged, 0.99)
	} else {
		p.P50, p.P99 = summarize(p50s).Median, summarize(p99s).Median
	}
	if reqs > 0 {
		p.SrvUS = srvCPU * 1e6 / float64(reqs)
		p.CliUS = cliCPU * 1e6 / float64(reqs)
	}
	if srvCap > 0 {
		p.SrvUtil = srvCPU / srvCap
	}
	if cliCap > 0 {
		p.CliUtil = cliCPU / cliCap
	}
	p.Limit = limitSide(p.SrvUtil, p.CliUtil)
	return p
}

func (e *env) cellReport(c *cell) cellOut {
	out := cellOut{
		Client: c.client, Server: c.server, Status: c.status, Reason: c.reason, Errors: c.errors, FailedRuns: c.failedRuns,
		Settings: settings{Transport: "http1", Gzip: false},
	}
	if c.host != nil {
		out.Verified = c.host.ok
		out.ByteIdentical = c.host.identical
		out.ResponseBytes = c.host.bytes
	}
	var pts []point
	for _, w := range e.inflightFor(c) {
		runs := c.runs[w]
		if len(runs) == 0 {
			continue
		}
		p := aggregate(runs, w, minInt(w, maxConns))
		pts = append(pts, p)
		out.Sweep = append(out.Sweep, sweepOut{Inflight: w, RPS: p.RPS, P50: p.P50, P99: p.P99})
	}
	medians := make([]float64, len(pts))
	for i, p := range pts {
		medians[i] = p.RPS.Median
	}
	if i := peakIndex(medians); i >= 0 {
		p := pts[i]
		out.Peak = &peakOut{
			Inflight: p.W, Conns: p.C, RPS: p.RPS, P50: p.P50, P99: p.P99,
			ServerCPUUS: p.SrvUS, ClientCPUUS: p.CliUS,
			ServerUtil: p.SrvUtil, ClientUtil: p.CliUtil, Limit: p.Limit,
		}
	}
	return out
}

// inflightFor is the in-flight sweep of a cell: the browser runs at its fixed 6 calls.
func (e *env) inflightFor(c *cell) []int {
	if c.client == hostBrowser {
		return []int{browserInflight}
	}
	return e.o.inflight
}

func (e *env) matrix(partial bool) matrixOut {
	m := matrixOut{
		Date:          e.started.Format(time.RFC3339),
		Machine:       machine(),
		WebrpcVersion: webrpcVersion(e.root),
		Rounds:        e.o.rounds,
		WarmupS:       e.o.warmup.Seconds(),
		DurationS:     e.o.duration.Seconds(),
		Inflight:      e.o.inflight,
		Payload:       payloadOut{Posts: e.posts, Bytes: len(e.goBody)},
		CPUSplit:      splitOut{PerfCores: e.perf, ServerThreads: e.S, ClientThreads: e.K},
		Servers:       serverNames,
		Clients:       clientNames,
		Partial:       partial,
	}
	for _, c := range e.cells {
		c.settle(e.inflightFor(c))
		m.Cells = append(m.Cells, e.cellReport(c))
	}
	return m
}

func (e *env) writeReports(partial bool) error {
	m := e.matrix(partial)
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	jsonPath := filepath.Join(e.outDir, "matrix.json")
	mdPath := filepath.Join(e.outDir, "matrix.md")
	if err := os.WriteFile(jsonPath, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(mdPath, []byte(markdown(m)), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s and %s\n", jsonPath, mdPath)
	return nil
}

// markdown renders the matrix: rows are clients, columns servers, each cell the peak median req/s.
func markdown(m matrixOut) string {
	cells := map[string]cellOut{}
	for _, c := range m.Cells {
		cells[c.Client+"/"+c.Server] = c
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# webrpc matrix\n\n")
	if m.Partial {
		fmt.Fprintf(&b, "**Partial run:** it stopped before every round finished; only the completed runs are shown.\n\n")
	}
	fmt.Fprintf(&b, "Run %s on %s. %d performance cores: server %d threads, client %d threads.\n",
		m.Date, m.Machine, m.CPUSplit.PerfCores, m.CPUSplit.ServerThreads, m.CPUSplit.ClientThreads)
	fmt.Fprintf(&b, "%d round(s), %gs warmup, %gs measured, in-flight %s. Peak median req/s shown.\n",
		m.Rounds, m.WarmupS, m.DurationS, joinInts(m.Inflight))
	fmt.Fprintf(&b, "(S) server limits, (C) client limits; no mark when neither side passes 0.8 utilization.\n\n")
	fmt.Fprintf(&b, "| client \\ server | Go | Rust | Node | Python |\n|---|---|---|---|---|\n")
	label := map[string]string{hostGo: "Go", hostRust: "Rust", hostNode: "Node", hostPython: "Python", hostBrowser: "Browser"}
	for _, cl := range m.Clients {
		fmt.Fprintf(&b, "| %s |", label[cl])
		for _, sv := range m.Servers {
			fmt.Fprintf(&b, " %s |", cellText(cells[cl+"/"+sv]))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")

	for _, c := range m.Cells {
		if c.Status == "failed" {
			fmt.Fprintf(&b, "- %s to %s failed: %s\n", label[c.Client], label[c.Server], c.Reason)
		}
	}
	fmt.Fprintf(&b, "- Browser row: 6 calls in flight, gzip off, each host serves the bench page with -static. The browser's own CPU is not sampled.\n")
	return b.String()
}

func cellText(c cellOut) string {
	switch c.Status {
	case "skipped":
		return "–"
	case "failed":
		return "failed"
	}
	if c.Peak == nil {
		return "no data"
	}
	mark := map[string]string{"server": " (S)", "client": " (C)"}[c.Peak.Limit]
	txt := commas(int64(c.Peak.RPS.Median)) + " req/s" + mark
	if c.Errors > 0 {
		txt += fmt.Sprintf(" [errors %d]", c.Errors)
	}
	return txt
}

func joinInts(xs []int) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = strconv.Itoa(x)
	}
	return strings.Join(s, ", ")
}

// commas formats n with thousands separators: 92400 -> 92,400.
func commas(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ",")
	if neg {
		out = "-" + out
	}
	return out
}

// machine names the CPU for matrix.json; falls back to the OS and arch.
func machine() string {
	for _, key := range []string{"machdep.cpu.brand_string", "hw.model"} {
		if out, err := exec.Command("sysctl", "-n", key).Output(); err == nil {
			if s := strings.TrimSpace(string(out)); s != "" {
				return s
			}
		}
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

// webrpcVersion reads the webrpc module version from go.mod.
func webrpcVersion(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "github.com/webrpc/webrpc" {
			return f[1]
		}
	}
	return ""
}
