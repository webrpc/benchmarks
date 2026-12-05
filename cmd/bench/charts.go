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
	for _, tp := range transports {
		charts = append(charts, statChart("Throughput, "+transportTitle[tp]+", Go client + server",
			fmt.Sprintf("end-to-end requests/s, %d concurrent calls, higher is better", s.Concurrency), pick(tp), true,
			func(r summary.Result) summary.Stat { return r.E2ERPS }, summary.FormatRPS))
	}
	latSub := func(what string) string {
		return fmt.Sprintf("%s at %d req/s, the same rate for every contender and transport, %d concurrent calls max, lower is better",
			what, s.Rate, s.Concurrency)
	}
	for _, tp := range transports {
		charts = append(charts, statChart("p99 latency, "+transportTitle[tp], latSub("open loop"), pick(tp), false,
			func(r summary.Result) summary.Stat { return r.P99ms }, summary.FormatMs))
	}
	for _, tp := range transports {
		charts = append(charts, statChart("Median latency (p50), "+transportTitle[tp], latSub("open loop"), pick(tp), false,
			func(r summary.Result) summary.Stat { return r.P50ms }, summary.FormatMs))
	}

	// Wire size: body bytes do not depend on the transport, use the first one.
	if len(transports) > 0 {
		c := summary.Chart{
			Title: "Response body size: identity vs gzip(body)",
			Sub:   "bytes of the HTTP response body, lower is better",
			Notes: []string{
				"gzip is computed offline from the identity body, not negotiated on the wire.",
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
	return charts
}

func own(c string) bool { return strings.HasPrefix(c, "webrpc") }

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

func statChart(title, sub string, rs []summary.Result, higherBetter bool,
	get func(summary.Result) summary.Stat, format func(float64) string) summary.Chart {
	rs = append([]summary.Result(nil), rs...)
	sort.SliceStable(rs, func(i, j int) bool {
		if higherBetter {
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
		b := summary.Bar{Label: r.Contender, Amount: format(st.Median), Own: own(r.Contender), Flagged: st.Flagged}
		if top > 0 {
			b.Value, b.Lo, b.Hi = round1(st.Median/top*100), round1(st.Min/top*100), round1(st.Max/top*100)
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}
