package loadgen

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
)

const (
	HTTP1 = "http1"
	H2TLS = "h2tls"
)

type Config struct {
	Target    string
	Transport string
	Mode      string // max | rate | size
	Addr      string // host:port
	Rate      int
	Duration  time.Duration
	Conns     int
	Cert      string
}

// Result is one JSON line of output. Phase and Round are filled in by the runner.
type Result struct {
	Target    string  `json:"target"`
	Transport string  `json:"transport"`
	Mode      string  `json:"mode"`
	Phase     string  `json:"phase,omitempty"`
	Round     int     `json:"round,omitempty"`
	Conns     int     `json:"conns,omitempty"`
	DurationS float64 `json:"duration_s,omitempty"`
	Requests  int64   `json:"requests,omitempty"`
	Errors    int64   `json:"errors"`
	FirstErr  string  `json:"first_error,omitempty"`
	RPS       float64 `json:"rps,omitempty"`
	Rate      int     `json:"rate,omitempty"`
	P50ms     float64 `json:"p50_ms,omitempty"`
	P90ms     float64 `json:"p90_ms,omitempty"`
	P99ms     float64 `json:"p99_ms,omitempty"`
	MaxMs     float64 `json:"max_ms,omitempty"`
	ReqBytes  int64   `json:"req_bytes,omitempty"`
	RespBytes int64   `json:"resp_bytes,omitempty"`
	GzipBytes int64   `json:"gzip_bytes,omitempty"`
}

func newTransport(cfg Config) (*http.Transport, error) {
	tr := &http.Transport{
		Protocols:           new(http.Protocols),
		DisableCompression:  true,
		MaxIdleConnsPerHost: 1,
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
		tr.Protocols.SetHTTP1(true)
	}
	return tr, nil
}

func baseURL(cfg Config) string {
	if cfg.Transport == H2TLS {
		return "https://" + cfg.Addr
	}
	return "http://" + cfg.Addr
}

// Run executes one measurement.
func Run(cfg Config) (Result, error) {
	f, ok := targets[cfg.Target]
	if !ok {
		return Result{}, fmt.Errorf("unknown target %q (have %v)", cfg.Target, Targets())
	}
	if cfg.Transport != HTTP1 && cfg.Transport != H2TLS {
		return Result{}, fmt.Errorf("unknown transport %q", cfg.Transport)
	}
	if cfg.Conns < 1 {
		cfg.Conns = 1
	}
	res := Result{Target: cfg.Target, Transport: cfg.Transport, Mode: cfg.Mode}
	if cfg.Mode == "size" {
		return runSize(cfg, f, res)
	}

	// One transport per worker: exactly one connection per virtual user.
	calls := make([]Call, cfg.Conns)
	trs := make([]*http.Transport, cfg.Conns)
	for i := range calls {
		tr, err := newTransport(cfg)
		if err != nil {
			return res, err
		}
		trs[i] = tr
		calls[i] = f(baseURL(cfg), &http.Client{Transport: tr})
	}
	defer func() {
		for _, tr := range trs {
			tr.CloseIdleConnections()
		}
	}()

	// Prime every connection so handshakes stay out of the measurement.
	var wg sync.WaitGroup
	primeErr := make(chan error, cfg.Conns)
	for _, c := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c(ctx); err != nil {
				primeErr <- err
			}
		}()
	}
	wg.Wait()
	close(primeErr)
	if err := <-primeErr; err != nil {
		res.Errors = 1
		res.FirstErr = "prime: " + err.Error()
		return res, fmt.Errorf("prime: %w", err)
	}

	var (
		reqs, errs atomic.Int64
		firstErr   atomic.Value
		hists      = make([]*hdrhistogram.Histogram, cfg.Conns)
	)
	for i := range hists {
		hists[i] = hdrhistogram.New(1, int64(60*time.Second/time.Microsecond), 3)
	}
	record := func(w int, since time.Time, err error) {
		if err != nil {
			errs.Add(1)
			firstErr.CompareAndSwap(nil, err.Error())
			return
		}
		reqs.Add(1)
		us := max(int64(1), time.Since(since).Microseconds())
		hists[w].RecordValue(min(us, hists[w].HighestTrackableValue()))
	}
	call := func(w int) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return calls[w](ctx)
	}

	start := time.Now()
	end := start.Add(cfg.Duration)
	switch cfg.Mode {
	case "max":
		for w := range calls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for time.Now().Before(end) {
					t0 := time.Now()
					record(w, t0, call(w))
				}
			}()
		}
	case "rate":
		if cfg.Rate < 1 {
			return res, fmt.Errorf("-rate must be >= 1 in rate mode")
		}
		res.Rate = cfg.Rate
		interval := time.Second / time.Duration(cfg.Rate)
		total := int(cfg.Duration / interval)
		// Intended start times; latency counts from here, not from when a worker got free.
		intended := make(chan time.Time, min(total, 1<<20))
		go func() {
			defer close(intended)
			for i := range total {
				at := start.Add(time.Duration(i) * interval)
				if d := time.Until(at); d > 0 {
					time.Sleep(d)
				}
				intended <- at
			}
		}()
		for w := range calls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for at := range intended {
					record(w, at, call(w))
				}
			}()
		}
	default:
		return res, fmt.Errorf("unknown mode %q", cfg.Mode)
	}
	wg.Wait()
	elapsed := time.Since(start)

	h := hdrhistogram.New(1, int64(60*time.Second/time.Microsecond), 3)
	for _, x := range hists {
		h.Merge(x)
	}
	ms := func(us int64) float64 { return float64(us) / 1000 }
	res.Conns = cfg.Conns
	res.DurationS = elapsed.Seconds()
	res.Requests = reqs.Load()
	res.Errors = errs.Load()
	res.RPS = float64(res.Requests) / elapsed.Seconds()
	res.P50ms = ms(h.ValueAtQuantile(50))
	res.P90ms = ms(h.ValueAtQuantile(90))
	res.P99ms = ms(h.ValueAtQuantile(99))
	res.MaxMs = ms(h.Max())
	if v, ok := firstErr.Load().(string); ok {
		res.FirstErr = v
	}
	if res.Errors > 0 {
		return res, fmt.Errorf("%d errors, first: %s", res.Errors, res.FirstErr)
	}
	return res, nil
}

// sizeRT records raw request and response body bytes on the wire (HTTP body level).
type sizeRT struct {
	http.RoundTripper
	mu       sync.Mutex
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
	if r.Body != nil {
		r = r.Clone(r.Context())
		r.Body = &countingBody{ReadCloser: r.Body, n: &s.reqBytes}
	}
	resp, err := s.RoundTripper.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, &s.respBody), resp.Body}
	return resp, nil
}

func runSize(cfg Config, f factory, res Result) (Result, error) {
	tr, err := newTransport(cfg)
	if err != nil {
		return res, err
	}
	defer tr.CloseIdleConnections()
	rt := &sizeRT{RoundTripper: tr}
	call := f(baseURL(cfg), &http.Client{Transport: rt})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := call(ctx); err != nil {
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
