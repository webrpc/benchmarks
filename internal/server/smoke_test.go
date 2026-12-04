package server_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	connectrpc "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/gen/pb/pbconnect"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv1"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv2"
	"github.com/webrpc/benchmarks/gen/webrpcsonic"
	"github.com/webrpc/benchmarks/internal/certgen"
	"github.com/webrpc/benchmarks/internal/restapi"
	"github.com/webrpc/benchmarks/internal/server/connect"
	"github.com/webrpc/benchmarks/internal/server/grpcbackend"
	"github.com/webrpc/benchmarks/internal/server/grpcgateway"
	"github.com/webrpc/benchmarks/internal/server/rest"
	"github.com/webrpc/benchmarks/internal/server/serve"
	"github.com/webrpc/benchmarks/internal/server/twirp"
	srvwebrpcjsonv1 "github.com/webrpc/benchmarks/internal/server/webrpcjsonv1"
	srvwebrpcjsonv2 "github.com/webrpc/benchmarks/internal/server/webrpcjsonv2"
	srvwebrpcsonic "github.com/webrpc/benchmarks/internal/server/webrpcsonic"
)

// protoRT records the HTTP protocol version the server actually spoke.
type protoRT struct {
	http.RoundTripper
	major atomic.Int32
}

func (p *protoRT) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := p.RoundTripper.RoundTrip(r)
	if resp != nil {
		p.major.Store(int32(resp.ProtoMajor))
	}
	return resp, err
}

func newClient(transport string) (*http.Client, *protoRT) {
	tr := &http.Transport{Protocols: new(http.Protocols)}
	if transport == serve.H2TLS {
		tr.Protocols.SetHTTP2(true)
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	} else {
		tr.Protocols.SetHTTP1(true)
	}
	rt := &protoRT{RoundTripper: tr}
	return &http.Client{Transport: rt}, rt
}

func start(t *testing.T, h http.Handler, transport, cert, key string) string {
	t.Helper()
	srv, err := serve.New(h, transport)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go serve.Serve(srv, ln, transport, cert, key)
	t.Cleanup(func() { srv.Close() })
	scheme := "http://"
	if transport == serve.H2TLS {
		scheme = "https://"
	}
	return scheme + ln.Addr().String()
}

func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func post(t *testing.T, hc *http.Client, url string, body []byte) []byte {
	t.Helper()
	resp, err := hc.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	return b
}

func TestBrowserFacingServers(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := certgen.Write(cert, key); err != nil {
		t.Fatal(err)
	}
	want := asJSON(t, fixture.Response())

	gw, stopGW, err := grpcgateway.New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopGW)

	type contender struct {
		name string
		h    http.Handler
		call func(t *testing.T, base string, hc *http.Client)
	}
	contenders := []contender{
		{"webrpc-jsonv1", srvwebrpcjsonv1.Handler(), func(t *testing.T, base string, hc *http.Client) {
			tweets, cursor, err := webrpcjsonv1.NewTimelineClient(base, hc).GetTimeline(context.Background(), fixture.WebrpcJSONV1Request())
			if err != nil {
				t.Fatal(err)
			}
			compare(t, want, map[string]any{"tweets": tweets, "nextCursor": cursor})
		}},
		{"webrpc-jsonv2", srvwebrpcjsonv2.Handler(), func(t *testing.T, base string, hc *http.Client) {
			tweets, cursor, err := webrpcjsonv2.NewTimelineClient(base, hc).GetTimeline(context.Background(), fixture.WebrpcJSONV2Request())
			if err != nil {
				t.Fatal(err)
			}
			compare(t, want, map[string]any{"tweets": tweets, "nextCursor": cursor})
		}},
		{"webrpc-sonic", srvwebrpcsonic.Handler(), func(t *testing.T, base string, hc *http.Client) {
			tweets, cursor, err := webrpcsonic.NewTimelineClient(base, hc).GetTimeline(context.Background(), fixture.WebrpcSonicRequest())
			if err != nil {
				t.Fatal(err)
			}
			compare(t, want, map[string]any{"tweets": tweets, "nextCursor": cursor})
		}},
		{"rest", rest.Handler(), func(t *testing.T, base string, hc *http.Client) {
			body, _ := json.Marshal(fixture.Request())
			var got restapi.TimelineResponse
			if err := json.Unmarshal(post(t, hc, base+"/v1/timeline", body), &got); err != nil {
				t.Fatal(err)
			}
			compare(t, want, &got)
		}},
		{"grpc-gateway", gw, func(t *testing.T, base string, hc *http.Client) {
			body, _ := protojson.Marshal(fixture.PBRequest())
			var got pb.TimelineResponse
			if err := protojson.Unmarshal(post(t, hc, base+"/v1/timeline", body), &got); err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(&got, fixture.PBResponse()) {
				t.Fatal("grpc-gateway response differs from fixture")
			}
		}},
		{"connect-json", connect.Handler(), func(t *testing.T, base string, hc *http.Client) {
			c := pbconnect.NewTimelineClient(connectrpc.NewClient(connecthttp.NewTransport(hc, base, connecthttp.WithProtoJSON())))
			got, err := c.GetTimeline(context.Background(), fixture.PBRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, fixture.PBResponse()) {
				t.Fatal("connect-json response differs from fixture")
			}
		}},
		{"connect-proto", connect.Handler(), func(t *testing.T, base string, hc *http.Client) {
			c := pbconnect.NewTimelineClient(connectrpc.NewClient(connecthttp.NewTransport(hc, base)))
			got, err := c.GetTimeline(context.Background(), fixture.PBRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, fixture.PBResponse()) {
				t.Fatal("connect-proto response differs from fixture")
			}
		}},
		{"connect-grpcweb", connect.Handler(), func(t *testing.T, base string, hc *http.Client) {
			c := pbconnect.NewTimelineClient(connectrpc.NewClient(connecthttp.NewTransport(hc, base, connecthttp.WithGRPCWeb())))
			got, err := c.GetTimeline(context.Background(), fixture.PBRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, fixture.PBResponse()) {
				t.Fatal("connect-grpcweb response differs from fixture")
			}
		}},
		{"twirp-json", twirp.Handler(), func(t *testing.T, base string, hc *http.Client) {
			got, err := pb.NewTimelineJSONClient(base, hc).GetTimeline(context.Background(), fixture.PBRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, fixture.PBResponse()) {
				t.Fatal("twirp-json response differs from fixture")
			}
		}},
		{"twirp-proto", twirp.Handler(), func(t *testing.T, base string, hc *http.Client) {
			got, err := pb.NewTimelineProtobufClient(base, hc).GetTimeline(context.Background(), fixture.PBRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, fixture.PBResponse()) {
				t.Fatal("twirp-proto response differs from fixture")
			}
		}},
	}

	for _, c := range contenders {
		for _, transport := range []string{serve.HTTP1, serve.H2TLS} {
			t.Run(c.name+"/"+transport, func(t *testing.T) {
				base := start(t, c.h, transport, cert, key)
				hc, rt := newClient(transport)
				c.call(t, base, hc)
				wantMajor := int32(1)
				if transport == serve.H2TLS {
					wantMajor = 2
				}
				if got := rt.major.Load(); got != wantMajor {
					t.Fatalf("spoke HTTP/%d, want HTTP/%d", got, wantMajor)
				}
			})
		}
	}
}

func compare(t *testing.T, want any, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, asJSON(t, got)) {
		t.Fatal("decoded response differs from fixture")
	}
}

func TestGRPCBackend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpcbackend.New()
	go srv.Serve(ln)
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	got, err := pb.NewTimelineClient(conn).GetTimeline(context.Background(), fixture.PBRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got, fixture.PBResponse()) {
		t.Fatal("grpc response differs from fixture")
	}
}
