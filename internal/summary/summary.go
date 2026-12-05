// Package summary holds the summary.json model and its math.
package summary

import (
	"fmt"
	"sort"
)

// SpreadLimit flags a result whose (max-min)/median exceeds it.
const SpreadLimit = 0.15

type Stat struct {
	Median  float64 `json:"median"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Spread  float64 `json:"spread"`
	Flagged bool    `json:"flagged"`
	N       int     `json:"n"`
}

// Result is one contender on one transport. Throughput is end to end: Go client and server share the box.
type Result struct {
	Contender string `json:"contender"`
	Transport string `json:"transport"`
	E2ERPS    Stat   `json:"e2e_rps"`
	P50ms     Stat   `json:"p50_ms"`
	P90ms     Stat   `json:"p90_ms"`
	P99ms     Stat   `json:"p99_ms"`
	// Achieved rate and send lag of the paced rounds, to show the open loop kept its schedule.
	AchievedRPS  Stat `json:"achieved_rps"`
	SendLagP99ms Stat `json:"send_lag_p99_ms"`
	// Median CPU cores busy during max rounds, to show who saturated: the 2 pinned loadgen CPUs or the server.
	MaxLoadgenCores float64 `json:"max_loadgen_cores"`
	MaxServerCores  float64 `json:"max_server_cores"`
	// Median CPU cores busy during the paced rounds.
	RateLoadgenCores float64  `json:"rate_loadgen_cores"`
	RateServerCores  float64  `json:"rate_server_cores"`
	Errors           int64    `json:"errors"`
	FlaggedRounds    int      `json:"flagged_rounds"`
	FlagReasons      []string `json:"flag_reasons,omitempty"`
	ReqBytes         int64    `json:"req_bytes"`
	RespBytes        int64    `json:"resp_bytes"`
	GzipBytes        int64    `json:"gzip_bytes"`
}

// Bar is the website chart bar; Lo and Hi are the min-max whiskers on the same 0-100 scale.
type Bar struct {
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
	Amount string  `json:"amount"`
	Own    bool    `json:"own,omitempty"`
	Lo     float64 `json:"lo,omitempty"`
	Hi     float64 `json:"hi,omitempty"`
	// Flagged: spread above SpreadLimit or a failed round check; read the bar with caution.
	Flagged bool `json:"flagged,omitempty"`
}

type Chart struct {
	Title string   `json:"title"`
	Sub   string   `json:"sub"`
	Notes []string `json:"notes,omitempty"`
	// Footer replaces the default footer of the chart renderer.
	Footer string `json:"footer,omitempty"`
	Bars   []Bar  `json:"bars"`
}

type Summary struct {
	Date      string  `json:"date"`
	Machine   string  `json:"machine"`
	Arch      string  `json:"arch"`
	Rounds    int     `json:"rounds"`
	DurationS float64 `json:"duration_s"`
	// Concurrency is concurrent calls: one shared connection on h2tls, one connection per call on http1.
	Concurrency int `json:"concurrency"`
	// Rate is the one latency rate of every contender and transport.
	Rate    int      `json:"rate_rps"`
	Seed    int64    `json:"seed"`
	Skipped []string `json:"skipped,omitempty"`
	Results []Result `json:"results"`
	Charts  []Chart  `json:"charts"`
}

func Median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func NewStat(v []float64) Stat {
	if len(v) == 0 {
		return Stat{}
	}
	s := Stat{Median: Median(v), Min: v[0], Max: v[0], N: len(v)}
	for _, x := range v {
		s.Min = min(s.Min, x)
		s.Max = max(s.Max, x)
	}
	if s.Median > 0 {
		s.Spread = (s.Max - s.Min) / s.Median
		s.Flagged = s.Spread > SpreadLimit
	}
	return s
}

// RateFor is 50% of the lowest median max RPS, at least 1.
func RateFor(medians []float64) int {
	if len(medians) == 0 {
		return 1
	}
	lo := medians[0]
	for _, m := range medians {
		lo = min(lo, m)
	}
	return max(1, int(lo*0.5))
}

// CommonRate is RateFor over the medians of every contender on every transport, so one rate fits all.
func CommonRate(mediansByTransport map[string][]float64) int {
	var all []float64
	for _, m := range mediansByTransport {
		all = append(all, m...)
	}
	return RateFor(all)
}

func FormatRPS(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.1fk req/s", v/1000)
	}
	return fmt.Sprintf("%.0f req/s", v)
}

func FormatMs(v float64) string {
	if v < 10 {
		return fmt.Sprintf("%.2f ms", v)
	}
	return fmt.Sprintf("%.1f ms", v)
}

func FormatBytes(v int64) string {
	return fmt.Sprintf("%.1f KB", float64(v)/1000)
}
