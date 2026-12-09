package main

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/webrpc/benchmarks/internal/summary"
	"github.com/webrpc/benchmarks/loadgen"
)

func TestShuffledIsDeterministicPerSeed(t *testing.T) {
	in := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	seq := func(seed int64) [][]string {
		rng := rand.New(rand.NewSource(seed))
		var out [][]string
		for range 5 {
			out = append(out, shuffled(rng, in))
		}
		return out
	}
	if !reflect.DeepEqual(seq(42), seq(42)) {
		t.Fatal("same seed must give the same orders")
	}
	if reflect.DeepEqual(seq(42), seq(43)) {
		t.Fatal("different seeds should differ")
	}
	if !reflect.DeepEqual(in, []string{"a", "b", "c", "d", "e", "f", "g", "h"}) {
		t.Fatal("input must not be modified")
	}
}

func TestChartsDropPairsWithFewCleanRoundsAndMarkPreliminary(t *testing.T) {
	st := func(v float64) summary.Stat { return summary.Stat{Median: v, Min: v, Max: v, N: 1} }
	res := func(name string, total, kept int) summary.Result {
		return summary.Result{Contender: name, Transport: "http1", E2ERPS: st(5000), P99ms: st(1), P50ms: st(1), ServerCPUUSPerReq: st(100),
			Utilization: 0.2, LatencyRounds: total, LatencyRoundsKept: kept, LatencyDropped: kept*2 < total}
	}
	s := summary.Summary{
		Rounds: 1, Preliminary: true, Rate: 1000, Concurrency: 64, Conns: map[string]int{"http1": 6, "h2tls": 1},
		Results: []summary.Result{res("a", 10, 10), res("b", 10, 4), res("c", 10, 6)},
	}
	charts := buildCharts(s)
	if !strings.HasPrefix(charts[0].Title, "Server CPU per request") {
		t.Fatalf("server CPU chart must come first, got %q", charts[0].Title)
	}
	for _, c := range charts {
		if !strings.Contains(c.Sub, "preliminary, n=1") {
			t.Errorf("%q: subtitle lacks the preliminary marker: %q", c.Title, c.Sub)
		}
		if !strings.Contains(c.Title, "latency") {
			continue
		}
		if len(c.Bars) != 2 || c.Bars[0].Label != "a" || c.Bars[1].Label != "c" {
			t.Errorf("%q: want a and c charted: %+v", c.Title, c.Bars)
		}
		if !strings.Contains(c.Bars[1].Amount, "n=6/10") || !strings.Contains(c.Sub, "Left out, fewer than half the rounds clean: b") {
			t.Errorf("%q: n and the dropped pair must be shown: %q %q", c.Title, c.Bars[1].Amount, c.Sub)
		}
	}

	s.Results = []summary.Result{res("b", 10, 4)}
	for _, c := range buildCharts(s) {
		if strings.Contains(c.Title, "latency") && (len(c.Bars) != 0 || !strings.Contains(c.Sub, "NO BARS")) {
			t.Errorf("%q: an empty chart must say so: %q", c.Title, c.Sub)
		}
	}
}

func TestChartsHatchClientBoundServerCPU(t *testing.T) {
	st := summary.Stat{Median: 100, Min: 100, Max: 100, N: 1}
	s := summary.Summary{Rounds: 3, Conns: map[string]int{"http1": 6}, Results: []summary.Result{
		{Contender: "a", Transport: "http1", ServerCPUUSPerReq: st, ClientBound: true},
		{Contender: "b", Transport: "http1", ServerCPUUSPerReq: st},
	}}
	bars := buildCharts(s)[0].Bars
	if !bars[0].Flagged && !bars[1].Flagged || bars[0].Flagged == bars[1].Flagged {
		t.Fatalf("only the client-bound bar is hatched: %+v", bars)
	}
}

func TestCheckWire(t *testing.T) {
	ok := &wire{Protocol: "h2", ContentEncoding: "gzip"}
	if err := checkWire("h2tls", ok); err != nil {
		t.Fatal(err)
	}
	if checkWire("http1", ok) == nil {
		t.Fatal("h2 on an http1 run must fail")
	}
	if checkWire("h2tls", &wire{Protocol: "h2"}) == nil {
		t.Fatal("an uncompressed RPC must fail")
	}
	if checkWire("h2tls", nil) == nil {
		t.Fatal("no RPC seen must fail")
	}
}

func TestRetriesAndFlaggedRoundsStayOutOfLatencyMedians(t *testing.T) {
	e := &env{cells: map[string]*cell{}}
	round := func(n int, p99 float64, retries int, flags ...string) {
		r := loadgen.Result{Mode: "rate", Round: n, P50ms: 1, P99ms: p99, Retries: retries, Flags: flags, DurationS: 1}
		e.recordRate("http1", "a", r)
	}
	round(1, 2, 0)
	round(2, 3, 0)
	round(3, 90, 0, "send lag p99 9.00 ms > 5 ms")
	round(4, 80, 1) // retried: its first attempt failed the error budget
	got := e.results([]string{"http1"}, []string{"a"}, 100)[0]
	if got.LatencyRounds != 4 || got.LatencyRoundsKept != 2 || got.LatencyDropped {
		t.Fatalf("want 2 of 4 clean and not dropped: %+v", got)
	}
	if got.P99ms.Median != 2.5 || got.P99ms.N != 2 {
		t.Fatalf("median must come from the clean rounds: %+v", got.P99ms)
	}
	if got.Retries != 1 || got.FlaggedRounds != 2 || len(got.FlagReasons) != 2 {
		t.Fatalf("retry and flag must be reported: %+v", got)
	}
	round(5, 90, 0, "x")
	if got = e.results([]string{"http1"}, []string{"a"}, 100)[0]; !got.LatencyDropped {
		t.Fatalf("2 of 5 clean rounds is fewer than half: %+v", got)
	}
}

func TestSummarizeRunToleratesMissingPhases(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"rounds":2,"duration_s":10,"concurrency":64,"conns":6,"started":"2026-01-02T03:04:05Z","goos":"linux","goarch":"amd64","contenders":["rest"],"transport_order":["http1","h2tls"],"browser":true}`
	raw := `{"target":"rest","transport":"http1","phase":"max","round":1,"rps":1000}
{"target":"rest","transport":"http1","phase":"max","round":2,"rps":3000}
`
	for name, body := range map[string]string{"meta.json": meta, "raw/max-http1.jsonl": raw, "raw/max-h2tls.jsonl": raw} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := summarizeRun(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s summary.Summary
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Results) != 2 || s.Results[0].E2ERPS.Median != 2000 || s.Results[0].LatencyRounds != 0 {
		t.Fatalf("unexpected results: %+v", s.Results)
	}
}
