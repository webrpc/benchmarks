package main

import (
	"strings"
	"testing"
)

func TestSettleFailsOnlyWhenEveryRoundAtAWFailed(t *testing.T) {
	c := &cell{
		status: "ok",
		runs:   map[int][]runOut{16: {{}}, 64: {{}}},
		fails:  map[int][]string{16: {"round 2: boom"}, 64: nil},
	}
	c.settle([]int{16, 64})
	if c.status != "ok" || c.failedRuns != 1 {
		t.Errorf("one failed round of two: status=%q failedRuns=%d, want ok and 1", c.status, c.failedRuns)
	}

	c = &cell{
		status: "ok",
		runs:   map[int][]runOut{16: {{}}},
		fails:  map[int][]string{64: {"round 1: boom", "round 2: bang"}},
	}
	c.settle([]int{16, 64})
	if c.status != "failed" || !strings.Contains(c.reason, "W=64") || !strings.Contains(c.reason, "bang") {
		t.Errorf("all rounds failed at W=64: status=%q reason=%q", c.status, c.reason)
	}

	c = &cell{status: "ok", runs: map[int][]runOut{}}
	c.settle([]int{16})
	if c.status != "ok" {
		t.Errorf("a W that never ran (interrupted) must not fail the cell, got %q", c.status)
	}
}

func TestPartialReportIsMarked(t *testing.T) {
	if md := markdown(matrixOut{Partial: true}); !strings.Contains(md, "Partial run") {
		t.Errorf("partial markdown lacks the marker:\n%s", md)
	}
	if md := markdown(matrixOut{}); strings.Contains(md, "Partial run") {
		t.Errorf("complete markdown has the partial marker")
	}
}

func TestLineWriterSplitsLinesAcrossWrites(t *testing.T) {
	var got []string
	var sink strings.Builder
	l := &lineWriter{w: &sink, onLine: func(s string) { got = append(got, s) }}
	l.Write([]byte("a\nb"))
	l.Write([]byte("c\nd"))
	if len(got) != 2 || got[0] != "a" || got[1] != "bc" || sink.String() != "a\nbc\nd" {
		t.Errorf("lines=%v sink=%q", got, sink.String())
	}
}
