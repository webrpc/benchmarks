package loadgen

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"

	"github.com/webrpc/benchmarks/internal/proccpu"
)

const (
	HTTP1 = "http1"
	H2TLS = "h2tls"
)

const (
	// ErrorBudget is the largest tolerated share of failed requests in one round.
	ErrorBudget = 0.001
	// MinAchieved is the least share of the target rate a paced round must reach.
	MinAchieved = 0.97
	// DefaultMaxSendLagMs is the largest tolerated p99 of (actual send time - intended send time).
	DefaultMaxSendLagMs = 5.0

	// Protection only: a stuck call fails after this, but no deadline reaches the protocol layer.
	clientTimeout = 30 * time.Second
	// Stay under the 250 default MaxConcurrentStreams of Go's h2 server, so one connection holds.
	h2InflightCap = 200
)

type Config struct {
	Target      string
	Transport   string
	Mode        string // max | rate | size | check
	Addr        string // host:port
	Rate        int
	Duration    time.Duration
	Concurrency int // calls in flight; extra calls queue for a connection, as in a browser
	// Conns is the connection limit per host on http1: 6 like Chrome when 0. h2tls always uses one.
	Conns int
	Cert  string
	// NoGzip sends no Accept-Encoding and skips the gzipped-response check, for servers run with gzip off.
	NoGzip bool
	// MaxSendLagMs is the send lag p99 above which a paced round is flagged (default DefaultMaxSendLagMs).
	MaxSendLagMs float64
	// ServerPIDs are sampled for CPU time over the timed window only, after priming.
	ServerPIDs []int
}

// ChromeConnsPerHost is Chrome's HTTP/1.1 connection limit per host.
const ChromeConnsPerHost = 6

// ConnsFor is the connection limit a config runs with.
func ConnsFor(cfg Config) int {
	if cfg.Transport == H2TLS {
		return 1
	}
	if cfg.Conns > 0 {
		return cfg.Conns
	}
	return ChromeConnsPerHost
}

// Result is one JSON line of output. Phase, Round, Retries and the CPU fields are filled in by the runner.
type Result struct {
	Target      string `json:"target"`
	Transport   string `json:"transport"`
	Mode        string `json:"mode"`
	Phase       string `json:"phase,omitempty"`
	Round       int    `json:"round,omitempty"`
	Retries     int    `json:"retries,omitempty"`
	Concurrency int    `json:"concurrency,omitempty"`
	ConnLimit   int    `json:"conn_limit,omitempty"`
	// PeakConnections is the most connections open at once; http1 is flagged above ConnLimit.
	PeakConnections int64 `json:"peak_connections,omitempty"`
	// ElapsedS is the real length of the timed window, drain included; CPU cores divide by it.
	ElapsedS float64 `json:"elapsed_s,omitempty"`
	// Attempt is 1 for the first try of a round; Rejected marks a try the runner discarded and retried.
	Attempt      int      `json:"attempt,omitempty"`
	Rejected     bool     `json:"rejected,omitempty"`
	Gomaxprocs   int      `json:"gomaxprocs,omitempty"`
	Connections  int64    `json:"connections,omitempty"`
	DurationS    float64  `json:"duration_s,omitempty"`
	Requests     int64    `json:"requests,omitempty"`
	Errors       int64    `json:"errors"`
	FirstErr     string   `json:"first_error,omitempty"`
	RPS          float64  `json:"rps,omitempty"`
	Rate         int      `json:"rate,omitempty"`
	AchievedRPS  float64  `json:"achieved_rps,omitempty"`
	SendLagP99ms float64  `json:"send_lag_p99_ms,omitempty"`
	P50ms        float64  `json:"p50_ms,omitempty"`
	P90ms        float64  `json:"p90_ms,omitempty"`
	P99ms        float64  `json:"p99_ms,omitempty"`
	MaxMs        float64  `json:"max_ms,omitempty"`
	Flags        []string `json:"flags,omitempty"`
	LoadgenCPUs  float64  `json:"loadgen_cpu_s,omitempty"`
	ServerCPUs   float64  `json:"server_cpu_s,omitempty"`
	ReqBytes     int64    `json:"req_bytes,omitempty"`
	RespBytes    int64    `json:"resp_bytes,omitempty"`
	GzipBytes    int64    `json:"gzip_bytes,omitempty"`
	// Responses the client had to gunzip, and responses that came back uncompressed.
	GzipResponses  int64 `json:"gzip_responses,omitempty"`
	PlainResponses int64 `json:"plain_responses,omitempty"`
	// Verified: check mode deep-compared the decoded response with the fixture.
	Verified bool `json:"verified,omitempty"`
	// ServerCPUUSPerReq is server CPU time over completed calls, filled in by the runner.
	ServerCPUUSPerReq float64 `json:"server_cpu_us_per_req,omitempty"`
}

// ErrorRate is the share of failed requests; a round with no calls at all counts as fully failed.
func ErrorRate(r Result) float64 {
	n := r.Requests + r.Errors
	if n == 0 {
		return 1
	}
	return float64(r.Errors) / float64(n)
}

// Flags lists why a round must not be published unremarked.
func Flags(r Result, maxSendLagMs float64) []string {
	if maxSendLagMs <= 0 {
		maxSendLagMs = DefaultMaxSendLagMs
	}
	var f []string
	if r.Mode == "rate" && r.Rate > 0 {
		if r.AchievedRPS < MinAchieved*float64(r.Rate) {
			f = append(f, fmt.Sprintf("achieved %.0f req/s, %.1f%% of the %d target", r.AchievedRPS, r.AchievedRPS/float64(r.Rate)*100, r.Rate))
		}
		if r.SendLagP99ms > maxSendLagMs {
			f = append(f, fmt.Sprintf("send lag p99 %.2f ms > %.0f ms", r.SendLagP99ms, maxSendLagMs))
		}
	}
	if r.Mode != "size" && r.PlainResponses > 0 {
		f = append(f, fmt.Sprintf("%d responses were not gzipped", r.PlainResponses))
	}
	if r.Transport == HTTP1 && r.Mode != "size" && r.ConnLimit > 0 && r.PeakConnections > int64(r.ConnLimit) {
		f = append(f, fmt.Sprintf("http1 had %d connections open at once, limit %d", r.PeakConnections, r.ConnLimit))
	}
	if r.Transport == H2TLS && r.Mode != "size" && r.Connections > 1 {
		f = append(f, fmt.Sprintf("h2tls used %d connections, want 1", r.Connections))
	}
	return f
}

func newTransport(cfg Config, dials *atomic.Int64, open, peak *atomic.Int64) (*http.Transport, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Protocols: new(http.Protocols),
		// Like a browser, the transport adds Accept-Encoding: gzip and gunzips; size mode asks for identity itself.
		DisableCompression:  cfg.Mode == "size" || cfg.NoGzip,
		MaxIdleConnsPerHost: max(cfg.Concurrency, ConnsFor(cfg)),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := d.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			dials.Add(1)
			n := open.Add(1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			return &trackedConn{Conn: c, open: open}, nil
		},
	}
	if cfg.Transport == H2TLS {
		pem, err := os.ReadFile(cfg.Cert)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificate in %s", cfg.Cert)
		}
		tr.Protocols.SetHTTP2(true)
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}
	} else {
		// Chrome allows 6 HTTP/1.1 connections per host; further calls queue for one.
		tr.MaxConnsPerHost = ConnsFor(cfg)
		tr.Protocols.SetHTTP1(true)
	}
	return tr, nil
}

// trackedConn counts open connections: a pool that closes and re-dials still never exceeds its limit at once.
type trackedConn struct {
	net.Conn
	open *atomic.Int64
	once sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() { c.open.Add(-1) })
	return c.Conn.Close()
}

// gzipRT counts responses the transport had to gunzip, to prove the run used compressed responses.
type gzipRT struct {
	http.RoundTripper
	gz, plain atomic.Int64
}

func (g *gzipRT) RoundTrip(r *http.Request) (*http.Response, error) {
	// A browser, not the app, owns Accept-Encoding. connect-go pins it to identity, which would hide gzip from
	// the server and stop Go's transport from gunzipping, so drop it and let the transport negotiate gzip.
	r = r.Clone(r.Context())
	r.Header.Del("Accept-Encoding")
	resp, err := g.RoundTripper.RoundTrip(r)
	if err == nil {
		if resp.Uncompressed {
			g.gz.Add(1)
		} else {
			g.plain.Add(1)
		}
	}
	return resp, err
}

func newClient(rt http.RoundTripper) *http.Client {
	return &http.Client{Transport: rt, Timeout: clientTimeout}
}

func baseURL(cfg Config) string {
	if cfg.Transport == H2TLS {
		return "https://" + cfg.Addr
	}
	return "http://" + cfg.Addr
}

func newHist() *hdrhistogram.Histogram {
	return hdrhistogram.New(1, int64(60*time.Second/time.Microsecond), 3)
}

// collector gathers one round's outcomes from many goroutines.
type collector struct {
	mu       sync.Mutex
	lat, lag *hdrhistogram.Histogram
	reqs     int64
	errs     int64
	firstErr string
	lastDone time.Time
}

func newCollector() *collector { return &collector{lat: newHist(), lag: newHist()} }

func recordUS(h *hdrhistogram.Histogram, d time.Duration) {
	h.RecordValue(min(max(int64(1), d.Microseconds()), h.HighestTrackableValue()))
}

func (c *collector) record(latency time.Duration, done time.Time, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if done.After(c.lastDone) {
		c.lastDone = done
	}
	if err != nil {
		c.errs++
		if c.firstErr == "" {
			c.firstErr = err.Error()
		}
		return
	}
	c.reqs++
	recordUS(c.lat, latency)
}

func (c *collector) recordLag(d time.Duration) {
	c.mu.Lock()
	recordUS(c.lag, max(d, 0))
	c.mu.Unlock()
}

// waitUntil sleeps to about 1 ms before at, then yields in a loop for a precise start.
func waitUntil(at time.Time) {
	if d := time.Until(at) - time.Millisecond; d > 0 {
		time.Sleep(d)
	}
	for time.Now().Before(at) {
		runtime.Gosched()
	}
}

// Run executes one measurement. Failed requests are counted, not fatal: the caller applies the error budget.
func Run(cfg Config) (Result, error) {
	f, ok := targets[cfg.Target]
	if !ok {
		return Result{}, fmt.Errorf("unknown target %q (have %v)", cfg.Target, Targets())
	}
	if cfg.Transport != HTTP1 && cfg.Transport != H2TLS {
		return Result{}, fmt.Errorf("unknown transport %q", cfg.Transport)
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	res := Result{Target: cfg.Target, Transport: cfg.Transport, Mode: cfg.Mode, Gomaxprocs: runtime.GOMAXPROCS(0)}
	if cfg.Mode == "size" {
		return runSize(cfg, f, res)
	}
	if cfg.Mode != "max" && cfg.Mode != "rate" && cfg.Mode != "check" {
		return res, fmt.Errorf("unknown mode %q", cfg.Mode)
	}
	if cfg.Mode == "rate" && cfg.Rate < 1 {
		return res, fmt.Errorf("-rate must be >= 1 in rate mode")
	}

	// One shared transport: h2tls multiplexes every call over one connection, like a browser.
	var dials, open, peak atomic.Int64
	tr, err := newTransport(cfg, &dials, &open, &peak)
	if err != nil {
		return res, err
	}
	defer tr.CloseIdleConnections()
	grt := &gzipRT{RoundTripper: tr}
	call := f(baseURL(cfg), newClient(grt), cfg.Mode == "check")
	if cfg.Mode == "check" {
		res.ConnLimit = ConnsFor(cfg)
		if err := call(context.Background()); err != nil {
			res.Errors, res.FirstErr = 1, err.Error()
			return res, err
		}
		res.GzipResponses, res.PlainResponses = grt.gz.Load(), grt.plain.Load()
		res.Verified = true
		if res.PlainResponses > 0 && !cfg.NoGzip {
			err := fmt.Errorf("response was not gzipped although the client sent Accept-Encoding: gzip")
			res.Errors, res.FirstErr = 1, err.Error()
			return res, err
		}
		return res, nil
	}

	// Prime outside the measurement. The first call is alone so h2 dials exactly once.
	if err := call(context.Background()); err != nil {
		return primeFailed(res, err)
	}
	var wg sync.WaitGroup
	primeErr := make(chan error, cfg.Concurrency)
	for range cfg.Concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := call(context.Background()); err != nil {
				primeErr <- err
			}
		}()
	}
	wg.Wait()
	close(primeErr)
	if err := <-primeErr; err != nil {
		return primeFailed(res, err)
	}

	col := newCollector()
	srv0, self0 := proccpu.Total(cfg.ServerPIDs), proccpu.Self()
	start := time.Now()
	res.DurationS = cfg.Duration.Seconds()
	switch cfg.Mode {
	case "max":
		runMax(cfg, call, col, start, &wg)
		res.RPS = float64(col.reqs) / res.DurationS
	case "rate":
		runRate(cfg, call, col, start, &wg)
		res.Rate = cfg.Rate
		interval := time.Second / time.Duration(cfg.Rate)
		res.AchievedRPS = float64(col.reqs+col.errs) / (col.lastDone.Sub(start) + interval).Seconds()
		res.SendLagP99ms = float64(col.lag.ValueAtQuantile(99)) / 1000
	}
	res.ElapsedS = time.Since(start).Seconds()
	res.LoadgenCPUs = proccpu.Self() - self0
	if len(cfg.ServerPIDs) > 0 {
		res.ServerCPUs = proccpu.Total(cfg.ServerPIDs) - srv0
	}
	res.PeakConnections = peak.Load()
	ms := func(us int64) float64 { return float64(us) / 1000 }
	res.Concurrency = cfg.Concurrency
	res.ConnLimit = ConnsFor(cfg)
	res.GzipResponses, res.PlainResponses = grt.gz.Load(), grt.plain.Load()
	res.Connections = dials.Load()
	res.Requests, res.Errors, res.FirstErr = col.reqs, col.errs, col.firstErr
	res.P50ms = ms(col.lat.ValueAtQuantile(50))
	res.P90ms = ms(col.lat.ValueAtQuantile(90))
	res.P99ms = ms(col.lat.ValueAtQuantile(99))
	res.MaxMs = ms(col.lat.Max())
	res.Flags = Flags(res, cfg.MaxSendLagMs)
	return res, nil
}

func primeFailed(res Result, err error) (Result, error) {
	res.Errors = 1
	res.FirstErr = "prime: " + err.Error()
	return res, fmt.Errorf("prime: %w", err)
}

// runMax is closed loop. The clock stops at Duration: only calls that complete before it count.
func runMax(cfg Config, call Call, col *collector, start time.Time, wg *sync.WaitGroup) {
	end := start.Add(cfg.Duration)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := time.AfterFunc(cfg.Duration, cancel)
	defer stop.Stop()
	for range cfg.Concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(end) {
				t0 := time.Now()
				err := call(ctx)
				done := time.Now()
				if !done.Before(end) {
					return
				}
				col.record(done.Sub(t0), done, err)
			}
		}()
	}
	wg.Wait()
}

// runRate is open loop: every call is dispatched on its own at its intended time and its latency
// counts from that time, so a slow server cannot slow the load down (no coordinated omission).
func runRate(cfg Config, call Call, col *collector, start time.Time, wg *sync.WaitGroup) {
	interval := time.Second / time.Duration(cfg.Rate)
	total := int(cfg.Duration / interval)
	limit := 4 * cfg.Concurrency
	if cfg.Transport == H2TLS {
		limit = min(limit, h2InflightCap)
	}
	inflight := make(chan struct{}, limit)
	for i := range total {
		at := start.Add(time.Duration(i) * interval)
		waitUntil(at)
		// Blocks only at the in-flight cap; the wait then shows up as send lag and latency.
		inflight <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-inflight }()
			t0 := time.Now()
			col.recordLag(t0.Sub(at))
			err := call(context.Background())
			done := time.Now()
			col.record(done.Sub(at), done, err)
		}()
	}
	wg.Wait()
}

// sizeRT records raw request and response body bytes (HTTP body level) and rejects compressed responses.
type sizeRT struct {
	http.RoundTripper
	reqBytes int64
	respBody bytes.Buffer
}

type countingBody struct {
	io.ReadCloser
	n *int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	*c.n += int64(n)
	return n, err
}

func (s *sizeRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if r.Body != nil {
		r.Body = &countingBody{ReadCloser: r.Body, n: &s.reqBytes}
	}
	// The transport adds no Accept-Encoding in size mode; say identity so no server compresses.
	r.Header.Set("Accept-Encoding", "identity")
	resp, err := s.RoundTripper.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	// Sizes are identity bodies; a compressed response would silently skew the comparison.
	for _, h := range []string{"Content-Encoding", "Grpc-Encoding"} {
		if v := resp.Header.Get(h); v != "" && v != "identity" {
			resp.Body.Close()
			return nil, fmt.Errorf("response carries %s: %s, sizes would not be identity", h, v)
		}
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, &s.respBody), resp.Body}
	return resp, nil
}

func runSize(cfg Config, f factory, res Result) (Result, error) {
	var dials, open, peak atomic.Int64
	tr, err := newTransport(cfg, &dials, &open, &peak)
	if err != nil {
		return res, err
	}
	defer tr.CloseIdleConnections()
	rt := &sizeRT{RoundTripper: tr}
	call := f(baseURL(cfg), newClient(rt), false)
	if err := call(context.Background()); err != nil {
		res.Errors = 1
		res.FirstErr = err.Error()
		return res, err
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(rt.respBody.Bytes())
	zw.Close()
	res.ReqBytes = rt.reqBytes
	res.RespBytes = int64(rt.respBody.Len())
	res.GzipBytes = int64(gz.Len())
	return res, nil
}
