package loadgen_test

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/internal/certgen"
	"github.com/webrpc/benchmarks/internal/server/connect"
	"github.com/webrpc/benchmarks/internal/server/grpcgateway"
	"github.com/webrpc/benchmarks/internal/server/rest"
	"github.com/webrpc/benchmarks/internal/server/serve"
	"github.com/webrpc/benchmarks/internal/server/twirp"
	srvv1 "github.com/webrpc/benchmarks/internal/server/webrpcjsonv1"
	srvv2 "github.com/webrpc/benchmarks/internal/server/webrpcjsonv2"
	srvsonic "github.com/webrpc/benchmarks/internal/server/webrpcsonic"
	"github.com/webrpc/benchmarks/loadgen"
)

// fakeGRPCWeb stands in for Envoy: it answers gRPC-Web framed protobuf.
func fakeGRPCWeb() http.Handler {
	payload, _ := proto.Marshal(fixture.PBResponse())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/grpc-web+proto")
		frame := make([]byte, 5, 5+len(payload))
		binary.BigEndian.PutUint32(frame[1:], uint32(len(payload)))
		w.Write(append(frame, payload...))
		trailer := []byte("grpc-status: 0\r\n")
		tf := make([]byte, 5, 5+len(trailer))
		tf[0] = 0x80
		binary.BigEndian.PutUint32(tf[1:], uint32(len(trailer)))
		w.Write(append(tf, trailer...))
	})
}

func TestCheckWithoutGzip(t *testing.T) {
	srv, err := serve.New(srvsonic.Handler(), serve.HTTP1)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go serve.Serve(srv, ln, serve.HTTP1, "", "")
	t.Cleanup(func() { srv.Close() })
	cfg := loadgen.Config{Target: "webrpc-sonic", Transport: serve.HTTP1, Addr: ln.Addr().String(), Mode: "check", NoGzip: true}
	r, err := loadgen.Run(cfg)
	if err != nil || !r.Verified || r.GzipResponses != 0 || r.PlainResponses != 1 {
		t.Fatalf("check without gzip: %+v %v", r, err)
	}
	cfg.NoGzip = false
	if _, err := loadgen.Run(cfg); err == nil {
		t.Fatal("check with gzip: want an error for a plain response")
	}
}

func TestAllTargets(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := certgen.Write(cert, key); err != nil {
		t.Fatal(err)
	}
	gw, stop, err := grpcgateway.New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	handlers := map[string]http.Handler{
		"webrpc-jsonv1":   srvv1.Handler(),
		"webrpc-jsonv2":   srvv2.Handler(),
		"webrpc-sonic":    srvsonic.Handler(),
		"rest":            rest.Handler(),
		"grpc-gateway":    gw,
		"grpc-web":        fakeGRPCWeb(),
		"connect-json":    connect.Handler(),
		"connect-proto":   connect.Handler(),
		"connect-grpcweb": connect.Handler(),
		"twirp-json":      twirp.Handler(),
		"twirp-proto":     twirp.Handler(),
	}
	for name, h := range handlers {
		for _, tp := range []string{serve.HTTP1, serve.H2TLS} {
			t.Run(name+"/"+tp, func(t *testing.T) {
				srv, err := serve.New(serve.Gzip(h), tp) // every server runs with HTTP gzip on
				if err != nil {
					t.Fatal(err)
				}
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				go serve.Serve(srv, ln, tp, cert, key)
				t.Cleanup(func() { srv.Close() })
				cfg := loadgen.Config{Target: name, Transport: tp, Addr: ln.Addr().String(),
					Duration: 500 * time.Millisecond, Concurrency: 4, Cert: cert}

				cfg.Mode = "max"
				r, err := loadgen.Run(cfg)
				if err != nil || r.Requests == 0 || r.RPS <= 0 {
					t.Fatalf("max: %+v %v", r, err)
				}
				checkConnections(t, tp, r)
				if r.GzipResponses == 0 || r.PlainResponses != 0 {
					t.Fatalf("max: want only gzipped responses: %+v", r)
				}
				cfg.Mode = "check"
				r, err = loadgen.Run(cfg)
				if err != nil || !r.Verified || r.GzipResponses != 1 {
					t.Fatalf("check: %+v %v", r, err)
				}
				cfg.Mode = "max"
				cfg.Mode, cfg.Rate = "rate", 200
				r, err = loadgen.Run(cfg)
				if err != nil || r.Requests < 50 || r.P99ms <= 0 || r.AchievedRPS <= 0 {
					t.Fatalf("rate: %+v %v", r, err)
				}
				checkConnections(t, tp, r)
				cfg.Mode = "size"
				r, err = loadgen.Run(cfg)
				if err != nil || r.RespBytes == 0 || r.GzipBytes == 0 || r.GzipBytes >= r.RespBytes || r.ReqBytes == 0 {
					t.Fatalf("size: %+v %v", r, err)
				}
				t.Logf("%s %s: resp=%d gzip=%d req=%d", name, tp, r.RespBytes, r.GzipBytes, r.ReqBytes)
			})
		}
	}
}

// h2tls multiplexes every call over one connection; http1 never has more than its limit open at once.
func checkConnections(t *testing.T, tp string, r loadgen.Result) {
	t.Helper()
	switch {
	case tp == loadgen.H2TLS && r.Connections != 1:
		t.Fatalf("h2tls dialed %d connections, want 1", r.Connections)
	case tp == loadgen.HTTP1 && (r.PeakConnections < 1 || r.PeakConnections > int64(r.ConnLimit)):
		t.Fatalf("http1 had %d connections open at once, want 1..%d", r.PeakConnections, r.ConnLimit)
	}
}

func slow(d time.Duration, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(d)
		h.ServeHTTP(w, r)
	})
}

// The clock stops at Duration: with 150 ms calls and one worker only completions before 400 ms count.
func TestMaxModeStopsClockAtDuration(t *testing.T) {
	srv := httptest.NewServer(slow(150*time.Millisecond, rest.Handler()))
	t.Cleanup(srv.Close)
	cfg := loadgen.Config{Target: "rest", Transport: loadgen.HTTP1, Addr: srv.Listener.Addr().String(),
		Mode: "max", Duration: 400 * time.Millisecond, Concurrency: 1}
	r, err := loadgen.Run(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if r.Requests != 2 || r.Errors != 0 {
		t.Fatalf("want 2 completions before the cutoff, got %+v", r)
	}
	if r.DurationS != 0.4 || r.RPS != 5 {
		t.Fatalf("rate must be count/duration exactly: %+v", r)
	}
}

// A failing request is counted, not fatal; the runner applies the error budget.
func TestRequestErrorsAreCounted(t *testing.T) {
	var n atomic.Int64
	inner := rest.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) > 20 && n.Load()%10 == 0 { // spare the priming calls
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	cfg := loadgen.Config{Target: "rest", Transport: loadgen.HTTP1, Addr: srv.Listener.Addr().String(),
		Mode: "max", Duration: 300 * time.Millisecond, Concurrency: 2}
	r, err := loadgen.Run(cfg)
	if err != nil {
		t.Fatalf("request errors must not abort the run: %v", err)
	}
	if r.Errors == 0 || r.Requests == 0 || r.FirstErr == "" {
		t.Fatalf("errors not counted: %+v", r)
	}
	if loadgen.ErrorRate(r) <= loadgen.ErrorBudget {
		t.Fatalf("10%% failures must exceed the %.1f%% budget: %v", loadgen.ErrorBudget*100, loadgen.ErrorRate(r))
	}
}

func TestErrorRate(t *testing.T) {
	if got := loadgen.ErrorRate(loadgen.Result{Requests: 9990, Errors: 10}); got > loadgen.ErrorBudget {
		t.Fatalf("0.1%% is within budget, got %v", got)
	}
	if got := loadgen.ErrorRate(loadgen.Result{Requests: 9980, Errors: 20}); got <= loadgen.ErrorBudget {
		t.Fatalf("0.2%% is over budget, got %v", got)
	}
	if got := loadgen.ErrorRate(loadgen.Result{}); got != 1 {
		t.Fatalf("a round with no calls is fully failed, got %v", got)
	}
}

func TestRoundFlags(t *testing.T) {
	ok := loadgen.Result{Mode: "rate", Transport: loadgen.H2TLS, Rate: 1000, AchievedRPS: 990, SendLagP99ms: 0.4, Connections: 1}
	if f := loadgen.Flags(ok, 5); len(f) != 0 {
		t.Fatalf("clean round flagged: %v", f)
	}
	slowRate := ok
	slowRate.AchievedRPS = 960
	if f := loadgen.Flags(slowRate, 5); len(f) != 1 {
		t.Fatalf("achieved 96%% must flag once: %v", f)
	}
	lag := ok
	lag.SendLagP99ms = 6
	if f := loadgen.Flags(lag, 5); len(f) != 1 {
		t.Fatalf("send lag 6 ms must flag once at a 5 ms gate: %v", f)
	}
	conns := ok
	conns.Connections = 3
	if f := loadgen.Flags(conns, 5); len(f) != 1 {
		t.Fatalf("h2tls with 3 connections must flag: %v", f)
	}
	conns.Transport = loadgen.HTTP1
	if f := loadgen.Flags(conns, 5); len(f) != 0 {
		t.Fatalf("http1 re-dials are fine while the limit holds: %v", f)
	}
	conns.ConnLimit, conns.PeakConnections = 6, 7
	if f := loadgen.Flags(conns, 5); len(f) != 1 {
		t.Fatalf("http1 above its connection limit at once must flag: %v", f)
	}
	if f := loadgen.Flags(lag, 10); len(f) != 0 {
		t.Fatalf("the send lag gate is configurable: %v", f)
	}
}

// No call context carries a deadline, so no protocol sends a timeout header.
func TestNoProtocolDeadlines(t *testing.T) {
	var seen atomic.Value
	check := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, k := range []string{"Connect-Timeout-Ms", "Grpc-Timeout"} {
				if r.Header.Get(k) != "" {
					seen.Store(k + " on " + r.URL.Path)
				}
			}
			h.ServeHTTP(w, r)
		})
	}
	for name, h := range map[string]http.Handler{
		"connect-json": connect.Handler(), "connect-proto": connect.Handler(),
		"connect-grpcweb": connect.Handler(), "grpc-web": fakeGRPCWeb(), "twirp-proto": twirp.Handler(),
	} {
		srv := httptest.NewServer(check(h))
		cfg := loadgen.Config{Target: name, Transport: loadgen.HTTP1, Addr: srv.Listener.Addr().String(),
			Mode: "max", Duration: 100 * time.Millisecond, Concurrency: 2}
		if _, err := loadgen.Run(cfg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		srv.Close()
	}
	if v := seen.Load(); v != nil {
		t.Fatalf("timeout header sent: %v", v)
	}
}

// Size mode refuses compressed responses, because sizes must be identity bodies.
func TestSizeRejectsContentEncoding(t *testing.T) {
	for _, h := range []string{"Content-Encoding", "Grpc-Encoding"} {
		inner := rest.Handler()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(h, "gzip")
			inner.ServeHTTP(w, r)
		}))
		cfg := loadgen.Config{Target: "rest", Transport: loadgen.HTTP1, Addr: srv.Listener.Addr().String(), Mode: "size"}
		if _, err := loadgen.Run(cfg); err == nil || !strings.Contains(err.Error(), h) {
			t.Fatalf("%s: want an error naming the header, got %v", h, err)
		}
		srv.Close()
	}
}

func TestErrorsFailLoudly(t *testing.T) {
	cfg := loadgen.Config{Target: "rest", Transport: loadgen.HTTP1, Addr: "127.0.0.1:1", Mode: "max", Duration: time.Second, Concurrency: 1}
	if _, err := loadgen.Run(cfg); err == nil {
		t.Fatal("want error against a closed port")
	}
}
