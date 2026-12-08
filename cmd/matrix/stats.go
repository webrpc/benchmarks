package main

import (
	"math"
	"sort"

	"github.com/webrpc/benchmarks/matrix/go/hist"
)

// utilLimit is the utilization both sides must stay under for the cell to have no limit.
const utilLimit = 0.8

// spread is the median with the min and max over rounds.
type spread struct {
	Median float64 `json:"median"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
}

// mergeHists sums the latency histograms of several runs into a new one.
func mergeHists(hs ...hist.Hist) hist.Hist {
	out := hist.Hist{}
	for _, h := range hs {
		out.Merge(h)
	}
	return out
}

// percentileUS returns the bucket, in µs, that holds the p-th percentile (0 < p <= 1); 0 when empty.
func percentileUS(h hist.Hist, p float64) int64 {
	var total int64
	keys := make([]int64, 0, len(h))
	for k, n := range h {
		total += n
		keys = append(keys, k)
	}
	if total == 0 {
		return 0
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	rank := int64(math.Ceil(p * float64(total)))
	if rank < 1 {
		rank = 1
	}
	var cum int64
	for _, k := range keys {
		cum += h[k]
		if cum >= rank {
			return k
		}
	}
	return keys[len(keys)-1]
}

// percentileMS is percentileUS in milliseconds.
func percentileMS(h hist.Hist, p float64) float64 {
	return float64(percentileUS(h, p)) / 1000
}

// summarize returns the median, min and max of xs; zeros when empty.
func summarize(xs []float64) spread {
	if len(xs) == 0 {
		return spread{}
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	med := s[n/2]
	if n%2 == 0 {
		med = (s[n/2-1] + s[n/2]) / 2
	}
	return spread{Median: med, Min: s[0], Max: s[n-1]}
}

// limitSide names the side with the higher utilization, or "neither" when both are under utilLimit.
func limitSide(serverUtil, clientUtil float64) string {
	if serverUtil < utilLimit && clientUtil < utilLimit {
		return "neither"
	}
	if serverUtil >= clientUtil {
		return "server"
	}
	return "client"
}

// peakIndex returns the index of the highest median; ties keep the earlier index. -1 when empty.
func peakIndex(medians []float64) int {
	best := -1
	for i, m := range medians {
		if best < 0 || m > medians[best] {
			best = i
		}
	}
	return best
}
