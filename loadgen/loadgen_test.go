package loadgen_test

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"path/filepath"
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
				srv, err := serve.New(h, tp)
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
					Duration: 500 * time.Millisecond, Conns: 4, Cert: cert}

				cfg.Mode = "max"
				r, err := loadgen.Run(cfg)
				if err != nil || r.Requests == 0 || r.RPS <= 0 {
					t.Fatalf("max: %+v %v", r, err)
				}
				cfg.Mode, cfg.Rate = "rate", 200
				r, err = loadgen.Run(cfg)
				if err != nil || r.Requests < 50 || r.P99ms <= 0 {
					t.Fatalf("rate: %+v %v", r, err)
				}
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

func TestErrorsFailLoudly(t *testing.T) {
	cfg := loadgen.Config{Target: "rest", Transport: loadgen.HTTP1, Addr: "127.0.0.1:1", Mode: "max", Duration: time.Second, Conns: 1}
	if _, err := loadgen.Run(cfg); err == nil {
		t.Fatal("want error against a closed port")
	}
}
