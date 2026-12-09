package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/webrpc/benchmarks/internal/summary"
	"github.com/webrpc/benchmarks/loadgen"
)

// readRaw decodes every line of a raw jsonl file; a missing file is a phase that never ran.
func readRaw[T any](path string) []T {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var v T
		if json.Unmarshal(sc.Bytes(), &v) == nil {
			out = append(out, v)
		}
	}
	return out
}

// summarizeRun replays raw/*.jsonl through the live recorders and writes summary.json.
func summarizeRun(dir string) error {
	var m struct {
		Rounds      int      `json:"rounds"`
		DurationS   float64  `json:"duration_s"`
		Concurrency int      `json:"concurrency"`
		Conns       int      `json:"conns"`
		Seed        int64    `json:"seed"`
		Started     string   `json:"started"`
		CPU         string   `json:"cpu_model"`
		GOOS        string   `json:"goos"`
		GOARCH      string   `json:"goarch"`
		Skipped     []string `json:"skipped"`
		Contenders  []string `json:"contenders"`
		Transports  []string `json:"transport_order"`
		Browser     bool     `json:"browser"`
		BrowserTabs int      `json:"browser_tabs"`
		BrowserConc int      `json:"browser_concurrency"`
		Chromium    string   `json:"chromium_version"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	started, _ := time.Parse(time.RFC3339, m.Started)
	e := &env{runDir: dir, chromium: m.Chromium, cells: map[string]*cell{}, bcells: map[string]*bcell{}}
	e.o = opts{rounds: m.Rounds, duration: time.Duration(m.DurationS * float64(time.Second)), concurrency: m.Concurrency, conns: m.Conns,
		seed: m.Seed, browser: m.Browser, browserTabs: m.BrowserTabs, browserConcurrency: m.BrowserConc}
	e.o.maxSendLagMs = loadgen.DefaultMaxSendLagMs
	raw := func(name string) string { return filepath.Join(dir, "raw", name+".jsonl") }

	for _, tp := range m.Transports {
		for _, r := range readRaw[loadgen.Result](raw("max-" + tp)) {
			if !r.Rejected {
				e.recordMax(tp, r.Target, r)
			}
		}
		for _, r := range readRaw[loadgen.Result](raw("size-" + tp)) {
			k := e.cell(tp, r.Target)
			k.reqBytes, k.respBytes, k.gzipB = r.ReqBytes, r.RespBytes, r.GzipBytes
		}
		for _, r := range readRaw[browserRun](raw("browser-max-" + tp)) {
			if !r.Rejected {
				e.recordBrowserMax(tp, r.Contender, r.Round, r)
			}
		}
	}
	medians := map[string][]float64{}
	for _, tp := range m.Transports {
		for _, c := range m.Contenders {
			medians[tp] = append(medians[tp], summary.Median(e.cell(tp, c).maxRPS))
		}
	}
	rate := summary.CommonRate(medians)
	brate := 0
	if m.Browser {
		brate = e.browserRate(m.Transports, m.Contenders)
	}
	log.Printf("rate = %d req/s, browser rate = %d req/s", rate, brate)
	for _, tp := range m.Transports {
		for _, r := range readRaw[loadgen.Result](raw("rate-" + tp)) {
			if !r.Rejected {
				e.recordRate(tp, r.Target, r)
			}
		}
		for _, r := range readRaw[browserRun](raw("browser-rate-" + tp)) {
			if !r.Rejected {
				e.recordBrowserRate(tp, r.Contender, r.Round, r)
			}
		}
	}

	s := e.buildSummary(started.Format("2006-01-02"), m.CPU, m.GOOS+"/"+m.GOARCH, m.Skipped, m.Contenders, m.Transports, rate, brate)
	out, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), out, 0o644); err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, "summary.json"))
	return nil
}
