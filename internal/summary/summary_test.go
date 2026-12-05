package summary

import "testing"

func TestMedian(t *testing.T) {
	if got := Median([]float64{5, 1, 3}); got != 3 {
		t.Fatalf("odd: %v", got)
	}
	if got := Median([]float64{4, 1, 3, 2}); got != 2.5 {
		t.Fatalf("even: %v", got)
	}
}

func TestSpreadFlag(t *testing.T) {
	if s := NewStat([]float64{100, 110, 105}); s.Flagged {
		t.Fatalf("should not flag: %+v", s)
	}
	if s := NewStat([]float64{100, 130, 105}); !s.Flagged {
		t.Fatalf("should flag: %+v", s)
	}
}

func TestRateFor(t *testing.T) {
	if got := RateFor([]float64{40000, 10000, 25000}); got != 5000 {
		t.Fatalf("got %d", got)
	}
	if got := RateFor(nil); got != 1 {
		t.Fatalf("got %d", got)
	}
}

func TestCommonRateAcrossTransports(t *testing.T) {
	// The slowest median is on h2tls, so it sets the one rate for every transport.
	got := CommonRate(map[string][]float64{
		"http1": {40000, 30000},
		"h2tls": {60000, 12000},
	})
	if got != 6000 {
		t.Fatalf("got %d, want 6000", got)
	}
}
