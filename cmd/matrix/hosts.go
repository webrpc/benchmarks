package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	hostGo      = "go"
	hostRust    = "rust"
	hostNode    = "node"
	hostPython  = "python"
	hostBrowser = "browser"

	rpcPath         = "/rpc/Timeline/GetTimeline"
	browserInflight = 6
	maxConns        = 256
	readyTimeout    = 90 * time.Second
)

// serverNames are the matrix columns; clientNames the rows. The browser row only reaches the Go host.
var (
	serverNames = []string{hostGo, hostRust, hostNode, hostPython}
	clientNames = []string{hostGo, hostRust, hostNode, hostPython, hostBrowser}
	// hostOrder starts Go first: its response is the byte reference for every other host.
	hostOrder = []string{hostGo, hostRust, hostNode, hostPython, hostBrowser}
	hostPorts = map[string]int{hostGo: 18080, hostRust: 18081, hostNode: 18082, hostPython: 18083, hostBrowser: 18090}
)

var httpClient = &http.Client{
	Timeout:   10 * time.Second,
	Transport: &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 4},
}

// host is one server process and what its check found.
type host struct {
	name      string
	port      int
	p         *proc
	ok        bool
	reason    string
	identical bool
	bytes     int
}

func (h *host) addr() string { return fmt.Sprintf("127.0.0.1:%d", h.port) }

func (h *host) exited() bool {
	select {
	case <-h.p.done:
		return true
	default:
		return false
	}
}

func (e *env) path(rel string) string { return filepath.Join(e.root, rel) }

// startHosts starts each host, waits for it, checks it and keeps it up for the whole run.
// Only infrastructure problems return an error; a host that fails its check is marked and skipped.
func (e *env) startHosts() error {
	for _, name := range hostOrder {
		e.hosts[name] = &host{name: name, port: hostPorts[name]}
	}
	for _, name := range hostOrder {
		if err := e.startHost(e.hosts[name]); err != nil {
			return err
		}
	}
	return nil
}

func (e *env) startHost(h *host) error {
	if !portFree(h.port) {
		return fmt.Errorf("port %d is busy, so %s cannot start; stop the process holding it", h.port, h.name)
	}
	logf, err := os.Create(filepath.Join(e.logDir, h.name+"-server.log"))
	if err != nil {
		return err
	}
	cmd := e.serverCmd(h)
	cmd.Stdout, cmd.Stderr = logf, logf
	p, err := start(h.name+"-server", cmd)
	if err != nil {
		return err
	}
	e.procs = append(e.procs, p)
	h.p = p

	if err := e.waitReady(h); err != nil {
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		return e.failHost(h, "not ready: "+err.Error())
	}
	if err := e.loadgenCheck(h); err != nil {
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		return e.failHost(h, "loadgen check: "+err.Error())
	}
	body, err := postRPC(h, e.reqBody)
	if err != nil {
		return e.failHost(h, "fetch response: "+err.Error())
	}
	if h.name == hostGo {
		e.goBody = body
		e.posts = countTweets(body)
	}
	h.identical = len(e.goBody) > 0 && bytes.Equal(body, e.goBody)
	h.bytes = len(body)
	h.ok = true
	fmt.Printf("%-8s up on :%d  check ok  identical to Go: %v  %d B\n", h.name, h.port, h.identical, h.bytes)
	return nil
}

// failHost stops the host and records why. Its cells are then marked failed.
func (e *env) failHost(h *host, reason string) error {
	h.p.stop()
	h.reason = reason
	fmt.Printf("%-8s failed: %s\n", h.name, reason)
	return nil
}

// serverCmd is the command for one host. Server threads are S; Go gets GOMAXPROCS=S.
func (e *env) serverCmd(h *host) *exec.Cmd {
	addr := h.addr()
	S := strconv.Itoa(e.S)
	var cmd *exec.Cmd
	switch h.name {
	case hostGo:
		cmd = exec.Command(e.path("bin/webrpc-sonic"), "-gzip=false", "-addr", addr)
		cmd.Env = append(os.Environ(), "GOMAXPROCS="+S)
	case hostBrowser:
		cmd = exec.Command(e.path("bin/webrpc-sonic"), "-gzip", "-static", e.path("web/dist"), "-addr", addr)
		cmd.Env = append(os.Environ(), "GOMAXPROCS="+S)
	case hostRust:
		cmd = exec.Command(e.path("matrix/rust/target/release/server"), "--addr", addr, "--threads", S)
	case hostNode:
		cmd = exec.Command("node", e.path("matrix/node/dist/server.js"), "--addr", addr, "--threads", S)
	case hostPython:
		cmd = exec.Command(e.path("matrix/python/.venv/bin/python"), "server.py", "--addr", addr, "--threads", S)
		cmd.Dir = e.path("matrix/python")
	}
	return cmd
}

func (e *env) waitReady(h *host) error {
	deadline := time.Now().Add(readyTimeout)
	for {
		if h.exited() {
			return fmt.Errorf("process exited during startup")
		}
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		if _, err := postRPC(h, e.reqBody); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no 200 from %s within %s", h.addr(), readyTimeout)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// loadgenCheck deep-compares one response against the Go fixture. The browser host serves gzip.
func (e *env) loadgenCheck(h *host) error {
	args := []string{"-target", "webrpc-sonic", "-mode", "check",
		"-gzip=" + strconv.FormatBool(h.name == hostBrowser), "-addr", h.addr()}
	cmd := exec.CommandContext(e.ctx, e.path("bin/loadgen"), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%v: %s", err, firstLine(stderr.String()+"\n"+string(out)))
	}
	return nil
}

// postRPC sends one GetTimeline call with no Accept-Encoding, so the body is never gzipped.
func postRPC(h *host, body []byte) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPost, "http://"+h.addr()+rpcPath, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return b, fmt.Errorf("status %d", resp.StatusCode)
	}
	return b, nil
}

func countTweets(body []byte) int {
	var r struct {
		Tweets []json.RawMessage `json:"tweets"`
	}
	if json.Unmarshal(body, &r) != nil {
		return 0
	}
	return len(r.Tweets)
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

// buildCells makes the 5 x 4 grid. Browser to Rust, Node and Python is skipped by design.
func (e *env) buildCells() {
	for _, cl := range clientNames {
		for _, sv := range serverNames {
			c := &cell{client: cl, server: sv, status: "ok", runs: map[int][]runOut{}}
			switch {
			case cl == hostBrowser && sv != hostGo:
				c.status = "skipped"
				c.reason = "browser bench page is served same-origin only by the Go host (out of scope)"
			case cl == hostBrowser:
				c.host = e.hosts[hostBrowser]
			default:
				c.host = e.hosts[sv]
			}
			if c.status == "ok" && !c.host.ok {
				c.status = "failed"
				c.reason = c.host.reason
			}
			e.cells = append(e.cells, c)
		}
	}
}
