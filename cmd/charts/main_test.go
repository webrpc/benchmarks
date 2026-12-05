package main

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/webrpc/benchmarks/internal/summary"
)

func TestRenderWellFormed(t *testing.T) {
	c := summary.Chart{Title: "Throughput <&>", Sub: "higher is better", Bars: []summary.Bar{
		{Label: "webrpc-sonic", Value: 100, Amount: "41.2k req/s", Own: true, Lo: 90, Hi: 105},
		{Label: "rest", Value: 60, Amount: "25k req/s", Lo: 55, Hi: 66},
	}}
	d := xml.NewDecoder(strings.NewReader(render(c, "m & n")))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenderFlaggedAndNotes(t *testing.T) {
	c := summary.Chart{Title: "t", Sub: "s", Notes: []string{"note one"}, Footer: "own footer", Bars: []summary.Bar{
		{Label: "a", Value: 100, Amount: "1 ms", Flagged: true},
	}}
	out := render(c, "default footer")
	for _, want := range []string{"url(#hatch)", "\u00b1 1 ms", "note one", "own footer", "flagged"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "default footer") {
		t.Error("own footer must replace the default")
	}
}
