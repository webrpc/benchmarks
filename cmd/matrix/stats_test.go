package main

import (
	"testing"

	"github.com/webrpc/benchmarks/matrix/go/hist"
)

func TestMergeHists(t *testing.T) {
	a := hist.Hist{105: 2, 1200: 1}
	b := hist.Hist{105: 1, 50: 4}
	got := mergeHists(a, b, nil)
	want := hist.Hist{105: 3, 1200: 1, 50: 4}
	if len(got) != len(want) {
		t.Fatalf("keys %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("bucket %d = %d, want %d", k, got[k], v)
		}
	}
	if a[105] != 2 {
		t.Errorf("mergeHists changed its input: %v", a)
	}
}

func TestPercentile(t *testing.T) {
	// 100 calls: 90 at 1 ms, 9 at 5 ms, 1 at 50 ms.
	h := hist.Hist{1000: 90, 5000: 9, 50000: 1}
	cases := []struct {
		p    float64
		want int64
	}{
		{0.5, 1000},
		{0.9, 1000},
		{0.91, 5000},
		{0.99, 5000},
		{1.0, 50000},
	}
	for _, c := range cases {
		if got := percentileUS(h, c.p); got != c.want {
			t.Errorf("p%.2f = %d µs, want %d", c.p, got, c.want)
		}
	}
	if got := percentileMS(h, 0.99); got != 5 {
		t.Errorf("p99 = %v ms, want 5", got)
	}
	if got := percentileUS(hist.Hist{}, 0.5); got != 0 {
		t.Errorf("empty hist p50 = %d, want 0", got)
	}
}

func TestSummarize(t *testing.T) {
	odd := summarize([]float64{30, 10, 20})
	if odd.Median != 20 || odd.Min != 10 || odd.Max != 30 {
		t.Errorf("odd = %+v", odd)
	}
	even := summarize([]float64{4, 1, 3, 2})
	if even.Median != 2.5 || even.Min != 1 || even.Max != 4 {
		t.Errorf("even = %+v", even)
	}
	if (summarize(nil) != spread{}) {
		t.Errorf("empty = %+v, want zeros", summarize(nil))
	}
}

func TestLimitSide(t *testing.T) {
	cases := []struct {
		s, c float64
		want string
	}{
		{0.5, 0.6, "neither"},
		{0.95, 0.3, "server"},
		{0.3, 0.9, "client"},
		{0.85, 0.85, "server"},
		{0.8, 0, "server"},
	}
	for _, c := range cases {
		if got := limitSide(c.s, c.c); got != c.want {
			t.Errorf("limitSide(%v, %v) = %s, want %s", c.s, c.c, got, c.want)
		}
	}
}

func TestPeakIndex(t *testing.T) {
	if got := peakIndex([]float64{10, 30, 20}); got != 1 {
		t.Errorf("peak = %d, want 1", got)
	}
	if got := peakIndex([]float64{5, 9, 9, 1}); got != 1 {
		t.Errorf("tie peak = %d, want the earlier index 1", got)
	}
	if got := peakIndex(nil); got != -1 {
		t.Errorf("empty peak = %d, want -1", got)
	}
}
