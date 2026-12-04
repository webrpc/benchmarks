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
