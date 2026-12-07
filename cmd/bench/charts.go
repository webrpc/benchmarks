package main

import (
	"fmt"
	"log"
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
			"server + Envoy process CPU time / completed calls over the timed window at the achieved max, "+calls(tp), pick(tp), statOpts{
				get: func(r summary.Result) summary.Stat {
					st := r.ServerCPUUSPerReq
					st.Flagged = st.Flagged || r.ClientBound // an unsaturated server looks more expensive per call
					return st
				},
				format: summary.FormatUS,
			})
		c.Notes = append(c.Notes, "Excludes the load generator's CPU. Hatched: client-bound, the client may be the limit and the server not saturated.")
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
		return fmt.Sprintf("open loop at %d req/s, the same rate for every contender and transport, up to %d calls in flight, gzip, lower is better. Median of the clean rounds, n = clean/total rounds.",
			s.Rate, s.Concurrency)
	}
	// Flagged rounds stay in raw/ and results, but not in the median; a pair with fewer than half its rounds clean is left out.
	latency := func(title string, get func(summary.Result) summary.Stat) {
		for _, tp := range transports {
			c := statChart(title+", "+transportTitle[tp], latSub(tp), pick(tp), statOpts{
				get: get, format: summary.FormatMs, drop: func(r summary.Result) bool { return r.LatencyDropped },
				amount: func(r summary.Result, st summary.Stat) string {
					return fmt.Sprintf("%s · %.0f%% of max · n=%d/%d", summary.FormatMs(st.Median), r.Utilization*100, r.LatencyRoundsKept, r.LatencyRounds)
				},
			})
			c.Notes = append(c.Notes, "% of max: the common rate over this contender's own median max req/s. Flagged rounds are left out of the median.")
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
	}
	// The browser charts are the headline, so they come first; codec and bundle sizes close the page.
	if b := s.Browser; b != nil {
		charts = append(append(browserCharts(s, b), charts...), codecChart(b), bundleChart(b))
	}
	for i := range charts {
		if s.Preliminary {
			charts[i].Sub += fmt.Sprintf(" · preliminary, n=%d", s.Rounds)
		}
	}
	return charts
}

func browserCharts(s summary.Summary, b *summary.Browser) []summary.Chart {
	var out []summary.Chart
	var transports []string
	for _, t := range []string{"http1", "h2tls"} {
		for _, r := range b.Results {
			if r.Transport == t {
				transports = append(transports, t)
				break
			}
		}
	}
	// Browser results reuse the Go chart rows.
	pick := func(tp string) []summary.Result {
		var rs []summary.Result
		for _, r := range b.Results {
			if r.Transport == tp {
				rs = append(rs, summary.Result{Contender: r.Contender, Transport: tp, E2ERPS: r.MaxRPS, P50ms: r.P50ms, P99ms: r.P99ms, Utilization: r.Utilization,
					LatencyRounds: r.LatencyRounds, LatencyRoundsKept: r.LatencyRoundsKept, LatencyDropped: r.LatencyDropped})
			}
		}
		return rs
	}
	conns := func(tp string) string {
		return fmt.Sprintf("%s, %d calls in flight, %d tab(s), gzip. Chrome: max 6 connections per host on HTTP/1.1, 1 on HTTP/2", b.Chromium, b.Concurrency, b.Tabs)
	}
	note := "grpc-web is the official grpc-web client through Envoy."
	latency := func(title string, get func(summary.Result) summary.Stat) {
		for _, tp := range transports {
			c := statChart(title+", "+transportTitle[tp], fmt.Sprintf("open loop at %d req/s, the same rate for every contender and transport, %s, lower is better", b.Rate, conns(tp)), pick(tp), statOpts{
				get: get, format: summary.FormatMs, drop: func(r summary.Result) bool { return r.LatencyDropped },
				amount: func(r summary.Result, st summary.Stat) string {
					return fmt.Sprintf("%s · %.0f%% of max · n=%d/%d", summary.FormatMs(st.Median), r.Utilization*100, r.LatencyRoundsKept, r.LatencyRounds)
				},
			})
			c.Notes = append(c.Notes, "% of max: the common rate over this contender's own median browser max. Flagged rounds are left out of the median.", note)
			out = append(out, c)
		}
	}
	latency("Browser p50 latency", func(r summary.Result) summary.Stat { return r.P50ms })
	latency("Browser p99 latency", func(r summary.Result) summary.Stat { return r.P99ms })
	for _, tp := range transports {
		c := statChart("Browser max req/s, "+transportTitle[tp], "closed loop, "+conns(tp)+", higher is better", pick(tp), statOpts{
			higherBetter: true, get: func(r summary.Result) summary.Stat { return r.E2ERPS }, format: summary.FormatRPS,
		})
		c.Notes = append(c.Notes, "The limit may be the browser tab, not the server: compare with server CPU per request.", note)
		out = append(out, c)
	}
	return out
}

// shortOp is the part of a codec op name before its parenthesis.
func shortOp(n string) string {
	if i := strings.Index(n, " ("); i > 0 {
		return n[:i]
	}
	return n
}

func codecChart(b *summary.Browser) summary.Chart {
	c := summary.Chart{
		Title: "Browser codec: encode and decode of one response (µs, lower is better)",
		Sub:   fmt.Sprintf("%s, median of the codec rounds, no network", b.Chromium),
		Notes: []string{
			"json is webrpc's, REST's and grpc-gateway's client: it returns the plain parsed object, not a typed message.",
			"Other ops build typed messages, so compare decodes with that in mind.",
		},
	}
	if b.CodecShortBatches > 0 {
		c.Sub += fmt.Sprintf(" %d short batches: timings are less reliable.", b.CodecShortBatches)
	}
	var top float64
	for _, o := range b.Codec {
		top = max(top, o.EncodeUS, o.DecodeUS)
	}
	for _, o := range b.Codec {
		own := strings.HasPrefix(o.Name, "json")
		for _, v := range []struct {
			what string
			us   float64
		}{{"encode", o.EncodeUS}, {"decode", o.DecodeUS}} {
			c.Bars = append(c.Bars, summary.Bar{Label: shortOp(o.Name) + " " + v.what, Value: round1(v.us / top * 100), Amount: summary.FormatUS(v.us), Own: own, Flagged: b.CodecShortBatches > 0})
		}
	}
	return c
}

func bundleChart(b *summary.Browser) summary.Chart {
	c := summary.Chart{
		Title: "Browser client size, gzipped (lower is better)",
		Sub:   "shipped = bench page + the contender's script; client only = its client code without the harness",
		Notes: []string{"Each size is a bundle measured on its own; sizes are never subtracted."},
	}
	bs := append([]summary.BundleSize(nil), b.Bundles...)
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].ShippedGzipBytes < bs[j].ShippedGzipBytes })
	var top float64
	for _, x := range bs {
		top = max(top, float64(x.ShippedGzipBytes))
	}
	for _, x := range bs {
		c.Bars = append(c.Bars,
			summary.Bar{Label: x.Contender + " shipped", Value: round1(float64(x.ShippedGzipBytes) / top * 100), Amount: summary.FormatBytes(x.ShippedGzipBytes), Own: own(x.Contender)},
			summary.Bar{Label: x.Contender + " client only", Value: round1(float64(x.ClientGzipBytes) / top * 100), Amount: summary.FormatBytes(x.ClientGzipBytes), Own: own(x.Contender)})
	}
	return c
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
	drop         func(summary.Result) bool // pairs left out of the chart, named in its subtitle
	get          func(summary.Result) summary.Stat
	format       func(float64) string
	amount       func(summary.Result, summary.Stat) string // overrides format for the bar label
}

func statChart(title, sub string, in []summary.Result, o statOpts) summary.Chart {
	var rs []summary.Result
	var dropped []string
	for _, r := range in {
		if o.drop != nil && o.drop(r) {
			dropped = append(dropped, r.Contender)
			continue
		}
		rs = append(rs, r)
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
	if len(dropped) > 0 {
		c.Sub += " Left out, fewer than half the rounds clean: " + strings.Join(dropped, ", ") + "."
	}
	if len(rs) == 0 {
		log.Printf("WARNING: chart %q has no bars: every pair was flagged", title)
		c.Sub += " NO BARS: every pair was flagged."
	}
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
