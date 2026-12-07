package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/webrpc/benchmarks/internal/summary"
)

var transportTitle = map[string]string{"http1": "HTTP/1.1", "h2tls": "HTTP/2 + TLS"}

func buildCharts(s summary.Summary) []summary.Chart {
	var charts []summary.Chart
	transports := []string{}
	for _, t := range []string{"http1", "h2tls"} {
		for _, r := range s.Results {
			if r.Transport == t {
				transports = append(transports, t)
				break
			}
		}
	}
	pick := func(tp string) []summary.Result {
		var out []summary.Result
		for _, r := range s.Results {
			if r.Transport == tp {
				out = append(out, r)
			}
		}
		return out
	}
	calls := func(tp string) string {
		return fmt.Sprintf("%d calls in flight over %d connection(s), gzip", s.Concurrency, s.Conns[tp])
	}
	// Server CPU does not count the client, so it comes first.
	for _, tp := range transports {
		c := statChart("Server CPU per request (µs, lower is better), "+transportTitle[tp],
			"server + Envoy process CPU time / completed calls at max load, "+calls(tp), pick(tp), statOpts{
				get:    func(r summary.Result) summary.Stat { return r.ServerCPUUSPerReq },
				format: summary.FormatUS,
			})
		c.Notes = append(c.Notes, "Excludes the load generator's CPU.")
		charts = append(charts, c)
	}
	for _, tp := range transports {
		c := statChart("Throughput, "+transportTitle[tp]+", Go client + server",
			"end-to-end requests/s, "+calls(tp)+", higher is better", pick(tp), statOpts{
				higherBetter: true,
				get:          func(r summary.Result) summary.Stat { return r.E2ERPS },
				format:       summary.FormatRPS,
				amount: func(r summary.Result, st summary.Stat) string {
					return fmt.Sprintf("%s · %.1f/%.1fc", summary.FormatRPS(st.Median), r.MaxLoadgenCores, r.MaxServerCores)
				},
			})
		c.Notes = append(c.Notes, "Cores used, loadgen / server. Hatched when client-bound: loadgen cores >= server cores, so the client may set the limit.")
		charts = append(charts, c)
	}
	latSub := func(tp string) string {
		return fmt.Sprintf("open loop at %d req/s, the same rate for every contender and transport, up to %d calls in flight, gzip, lower is better",
			s.Rate, s.Concurrency)
	}
	// Flagged contender+transport pairs stay in results, with their flags, but are not charted.
	latency := func(title string, get func(summary.Result) summary.Stat) {
		for _, tp := range transports {
			c := statChart(title+", "+transportTitle[tp], latSub(tp), pick(tp), statOpts{
				get: get, format: summary.FormatMs, dropFlagged: true,
				amount: func(r summary.Result, st summary.Stat) string {
					return fmt.Sprintf("%s · %.0f%% of max", summary.FormatMs(st.Median), r.Utilization*100)
				},
			})
			c.Notes = append(c.Notes, "% of max: the common rate over this contender's own median max req/s. Flagged pairs are left out.")
			charts = append(charts, c)
		}
	}
	latency("p99 latency", func(r summary.Result) summary.Stat { return r.P99ms })
	latency("Median latency (p50)", func(r summary.Result) summary.Stat { return r.P50ms })

	// Wire size: body bytes do not depend on the transport, use the first one.
	if len(transports) > 0 {
		c := summary.Chart{
			Title: "Response body size: identity vs gzip(body)",
			Sub:   "bytes of the HTTP response body, lower is better",
			Notes: []string{
				"Identity bodies are requested with Accept-Encoding: identity; gzip is computed offline from them.",
				"gRPC-Web bodies include the 5-byte frame header and the trailer frame.",
			},
			Footer: fmt.Sprintf("%s · %s · %s · one deterministic measurement per contender · purple = webrpc", s.Machine, s.Arch, s.Date),
		}
		rs := pick(transports[0])
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].RespBytes < rs[j].RespBytes })
		var top float64
		for _, r := range rs {
			top = max(top, float64(r.RespBytes))
		}
		for _, r := range rs {
			c.Bars = append(c.Bars,
				summary.Bar{Label: r.Contender, Value: round1(float64(r.RespBytes) / top * 100), Amount: summary.FormatBytes(r.RespBytes), Own: own(r.Contender)},
				summary.Bar{Label: r.Contender + " gzip(body)", Value: round1(float64(r.GzipBytes) / top * 100), Amount: summary.FormatBytes(r.GzipBytes), Own: own(r.Contender)})
		}
		charts = append(charts, c)
	}
	for i := range charts {
		for _, k := range sortedKeys(s.ContenderNotes) {
			charts[i].Notes = append(charts[i].Notes, k+": "+s.ContenderNotes[k]+".")
		}
		if s.Preliminary {
			charts[i].Sub += fmt.Sprintf(" · preliminary, n=%d", s.Rounds)
		}
	}
	return charts
}

func sortedKeys(m map[string]string) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

func own(c string) bool { return strings.HasPrefix(c, "webrpc") }

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

type statOpts struct {
	higherBetter bool
	dropFlagged  bool
	get          func(summary.Result) summary.Stat
	format       func(float64) string
	amount       func(summary.Result, summary.Stat) string // overrides format for the bar label
}

func statChart(title, sub string, in []summary.Result, o statOpts) summary.Chart {
	var rs []summary.Result
	for _, r := range in {
		if !(o.dropFlagged && o.get(r).Flagged) {
			rs = append(rs, r)
		}
	}
	get := o.get
	sort.SliceStable(rs, func(i, j int) bool {
		if o.higherBetter {
			return get(rs[i]).Median > get(rs[j]).Median
		}
		return get(rs[i]).Median < get(rs[j]).Median
	})
	var top float64
	for _, r := range rs {
		top = max(top, get(r).Median)
	}
	c := summary.Chart{Title: title, Sub: sub}
	for _, r := range rs {
		st := get(r)
		amt := o.format(st.Median)
		if o.amount != nil {
			amt = o.amount(r, st)
		}
		b := summary.Bar{Label: r.Contender, Amount: amt, Own: own(r.Contender), Flagged: st.Flagged}
		if top > 0 {
			b.Value, b.Lo, b.Hi = round1(st.Median/top*100), round1(st.Min/top*100), round1(st.Max/top*100)
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}
