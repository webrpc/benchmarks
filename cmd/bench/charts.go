package main

import (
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
		charts = append(charts, statChart("Throughput, "+transportTitle[tp],
			"requests per second, higher is better", pick(tp), true,
			func(r summary.Result) summary.Stat { return r.MaxRPS }, summary.FormatRPS, ""))
	}
	for _, tp := range transports {
		charts = append(charts, statChart("p99 latency, "+transportTitle[tp],
			"at a fixed request rate, lower is better", pick(tp), false,
			func(r summary.Result) summary.Stat { return r.P99ms }, summary.FormatMs, ""))
	}
	// p50 across both transports in one chart.
	var both []summary.Result
	for _, tp := range transports {
		both = append(both, pick(tp)...)
	}
	charts = append(charts, statChart("Median latency (p50), both transports",
		"at a fixed request rate, lower is better", both, false,
		func(r summary.Result) summary.Stat { return r.P50ms }, summary.FormatMs, "transport"))

	// Wire size: body bytes do not depend on the transport, use the first one.
	if len(transports) > 0 {
		c := summary.Chart{Title: "Wire size, response body", Sub: "bytes on the wire, JSON vs gzip, lower is better"}
		rs := pick(transports[0])
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].RespBytes < rs[j].RespBytes })
		var top float64
		for _, r := range rs {
			top = max(top, float64(r.RespBytes))
		}
		for _, r := range rs {
			c.Bars = append(c.Bars,
				summary.Bar{Label: r.Contender, Value: round1(float64(r.RespBytes) / top * 100), Amount: summary.FormatBytes(r.RespBytes), Own: own(r.Contender)},
				summary.Bar{Label: r.Contender + " gzip", Value: round1(float64(r.GzipBytes) / top * 100), Amount: summary.FormatBytes(r.GzipBytes), Own: own(r.Contender)})
		}
		charts = append(charts, c)
	}
	return charts
}

func own(c string) bool { return strings.HasPrefix(c, "webrpc") }

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

func statChart(title, sub string, rs []summary.Result, higherBetter bool,
	get func(summary.Result) summary.Stat, format func(float64) string, suffix string) summary.Chart {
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
		label := r.Contender
		if suffix == "transport" {
			label += " " + transportTitle[r.Transport]
		}
		b := summary.Bar{Label: label, Amount: format(st.Median), Own: own(r.Contender)}
		if top > 0 {
			b.Value, b.Lo, b.Hi = round1(st.Median/top*100), round1(st.Min/top*100), round1(st.Max/top*100)
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}
