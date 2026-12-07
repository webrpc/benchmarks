package main

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/webrpc/benchmarks/internal/summary"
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

func TestParseCPUTime(t *testing.T) {
	for in, want := range map[string]float64{"0:12.34": 12.34, "1:02.50": 62.5, "1:00:01.00": 3601, "": 0, "x": 0} {
		if got := parseCPUTime(in); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

func TestChartsDropFlaggedLatencyAndMarkPreliminary(t *testing.T) {
	st := func(v float64, flagged bool) summary.Stat {
		return summary.Stat{Median: v, Min: v, Max: v, N: 1, Flagged: flagged}
	}
	s := summary.Summary{
		Rounds: 1, Preliminary: true, Rate: 1000, Concurrency: 64, Conns: map[string]int{"http1": 6, "h2tls": 1},
		Results: []summary.Result{
			{Contender: "a", Transport: "http1", E2ERPS: st(5000, false), P99ms: st(1, false), P50ms: st(1, false), ServerCPUUSPerReq: st(100, false), Utilization: 0.2},
			{Contender: "b", Transport: "http1", E2ERPS: st(4000, false), P99ms: st(9, true), P50ms: st(2, true), ServerCPUUSPerReq: st(120, false), Utilization: 0.25},
		},
	}
	charts := buildCharts(s)
	if !strings.HasPrefix(charts[0].Title, "Server CPU per request") {
		t.Fatalf("server CPU chart must come first, got %q", charts[0].Title)
	}
	for _, c := range charts {
		if !strings.Contains(c.Sub, "preliminary, n=1") {
			t.Errorf("%q: subtitle lacks the preliminary marker: %q", c.Title, c.Sub)
		}
		if strings.Contains(c.Title, "latency") {
			if len(c.Bars) != 1 || c.Bars[0].Label != "a" || !strings.Contains(c.Bars[0].Amount, "20% of max") {
				t.Errorf("%q: flagged pair must be dropped and utilization shown: %+v", c.Title, c.Bars)
			}
		}
	}
}
