// Command charts renders summary.json into one SVG per chart plus charts/index.html.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/webrpc/benchmarks/internal/summary"
)

const (
	width    = 900
	labelW   = 230
	barX     = labelW + 16
	barMaxW  = 330
	rowH     = 28
	barH     = 14
	topPad   = 64
	footerH  = 34
	noteH    = 16
	subH     = 16
	styleCSS = `
.bg{fill:#f6f7f9}.title{fill:#1f2328;font:600 17px system-ui,sans-serif}
.sub,.foot{fill:#59636e;font:12px system-ui,sans-serif}
.lbl{fill:#1f2328;font:12px system-ui,sans-serif}.lbl.own{font-weight:700}
.amt{fill:#1f2328;font:12px ui-monospace,monospace}
.bar{fill:#8b95a1}.bar.own{fill:#6639ba}.hatch{stroke:#fff;stroke-width:2.5;opacity:.6}
.wh{stroke:#1f2328;stroke-width:1.5;opacity:.75}.grid{stroke:#d0d7de;stroke-width:1}
@media (prefers-color-scheme:dark){
.bg{fill:#171a1f}.title,.lbl,.amt{fill:#e6e9ed}.sub,.foot{fill:#a0a9b4}
.bar{fill:#7a8594}.bar.own{fill:#a98bf5}.wh{stroke:#e6e9ed}.grid{stroke:#343a42}}
`
)

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

const flagNote = "hatched bar, \u00b1: flagged (spread >15%, missed pacing, extra connections, ungzipped responses, or client-bound), read with caution"

// wrap breaks s at spaces into lines of at most n characters.
func wrap(s string, n int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && len(line)+1+len(w) > n {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	return append(lines, line)
}

func render(c summary.Chart, footer string) string {
	if c.Footer != "" {
		footer = c.Footer
	}
	notes := append([]string(nil), c.Notes...)
	for _, b := range c.Bars {
		if b.Flagged {
			notes = append(notes, flagNote)
			break
		}
	}
	subs := wrap(c.Sub, 140)
	top := topPad + (len(subs)-1)*subH
	h := top + len(c.Bars)*rowH + footerH + len(notes)*noteH
	scale := 100.0
	for _, b := range c.Bars {
		scale = max(scale, b.Hi, b.Value)
	}
	x := func(v float64) float64 { return barX + v/scale*barMaxW }
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`, width, h, width, h, html.EscapeString(c.Title))
	fmt.Fprintf(&sb, "<style>%s</style>", styleCSS)
	sb.WriteString(`<defs><pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line class="hatch" x1="0" y1="0" x2="0" y2="6"/></pattern></defs>`)
	fmt.Fprintf(&sb, `<rect class="bg" width="%d" height="%d" rx="8"/>`, width, h)
	fmt.Fprintf(&sb, `<text class="title" x="20" y="28">%s</text>`, html.EscapeString(c.Title))
	for i, l := range subs {
		fmt.Fprintf(&sb, `<text class="sub" x="20" y="%d">%s</text>`, 47+i*subH, html.EscapeString(l))
	}
	fmt.Fprintf(&sb, `<line class="grid" x1="%d" y1="%d" x2="%d" y2="%d"/>`, barX, top-6, barX, top+len(c.Bars)*rowH)
	for i, b := range c.Bars {
		cy := float64(top + i*rowH + rowH/2)
		cls := ""
		if b.Own {
			cls = " own"
		}
		fmt.Fprintf(&sb, `<text class="lbl%s" x="%d" y="%.1f" text-anchor="end">%s</text>`, cls, labelW, cy+4, html.EscapeString(b.Label))
		w := max(2, x(b.Value)-barX)
		fmt.Fprintf(&sb, `<path class="bar%s" d="M%d %.1f h%.1f a4 4 0 0 1 4 4 v%d a4 4 0 0 1 -4 4 h-%.1f z"><title>%s: %s%s</title></path>`,
			cls, barX, cy-barH/2, max(0, w-4), barH-8, max(0, w-4), html.EscapeString(b.Label), html.EscapeString(b.Amount), map[bool]string{true: " (flagged)"}[b.Flagged])
		amount := b.Amount
		if b.Flagged {
			fmt.Fprintf(&sb, `<path fill="url(#hatch)" d="M%d %.1f h%.1f a4 4 0 0 1 4 4 v%d a4 4 0 0 1 -4 4 h-%.1f z"/>`,
				barX, cy-barH/2, max(0, w-4), barH-8, max(0, w-4))
			amount = "\u00b1 " + amount
		}
		end := x(b.Value)
		if b.Hi > 0 {
			lo, hi := x(b.Lo), x(b.Hi)
			fmt.Fprintf(&sb, `<path class="wh" fill="none" d="M%.1f %.1f V%.1f M%.1f %.1f V%.1f M%.1f %.1f H%.1f"/>`,
				lo, cy-4, cy+4, hi, cy-4, cy+4, lo, cy, hi)
			end = max(end, hi)
		}
		fmt.Fprintf(&sb, `<text class="amt" x="%.1f" y="%.1f">%s</text>`, end+8, cy+4, html.EscapeString(amount))
	}
	for i, n := range notes {
		fmt.Fprintf(&sb, `<text class="foot" x="20" y="%d">%s</text>`, h-12-(len(notes)-i)*noteH, html.EscapeString(n))
	}
	fmt.Fprintf(&sb, `<text class="foot" x="20" y="%d">%s</text>`, h-12, html.EscapeString(footer))
	sb.WriteString(`</svg>`)
	return sb.String()
}

func main() {
	in := flag.String("summary", "", "path to summary.json")
	flag.Parse()
	if *in == "" {
		log.Fatal("usage: charts -summary results/<run>/summary.json")
	}
	b, err := os.ReadFile(*in)
	if err != nil {
		log.Fatal(err)
	}
	var s summary.Summary
	if err := json.Unmarshal(b, &s); err != nil {
		log.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(*in), "charts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	footer := fmt.Sprintf("%s · %s · %s · median of %d x %gs, whiskers min-max · purple = webrpc", s.Machine, s.Arch, s.Date, s.Rounds, s.DurationS)
	var page strings.Builder
	page.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>webrpc benchmarks</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>
:root{color-scheme:light dark}body{font:15px system-ui,sans-serif;margin:24px auto;max-width:800px;padding:0 16px;background:#eceef1;color:#1f2328}
@media (prefers-color-scheme:dark){body{background:#0e1013;color:#e6e9ed}}
img{width:100%;height:auto;display:block;margin:0 0 20px}</style></head><body><h1>webrpc benchmarks</h1>
`)
	for _, c := range s.Charts {
		name := slug(c.Title) + ".svg"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(render(c, footer)), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Fprintf(&page, `<img src="%s" alt="%s">`+"\n", name, html.EscapeString(c.Title))
	}
	page.WriteString("</body></html>\n")
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %d charts to %s", len(s.Charts), dir)
}
