// Package loadgen drives the benchmark contenders the way a browser would.
package loadgen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/gen/pb/pbconnect"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv1"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv2"
	"github.com/webrpc/benchmarks/gen/webrpcsonic"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// Call performs one full request and decodes the whole response.
type Call func(ctx context.Context) error

// factory builds a target's Call. With deep set, every call deep-compares the decoded response with the fixture.
type factory func(base string, hc *http.Client, deep bool) Call

var wantTweets = len(fixture.Response().Tweets)

var targets = map[string]factory{
	"webrpc-jsonv1": func(base string, hc *http.Client, deep bool) Call {
		c, req := webrpcjsonv1.NewTimelineClient(base, hc), fixture.WebrpcJSONV1Request()
		wantTw, wantCur := fixture.WebrpcJSONV1Response()
		return func(ctx context.Context) error {
			tw, cur, err := c.GetTimeline(ctx, req)
			return checkWebrpc(deep, tw, cur, wantTw, wantCur, err)
		}
	},
	"webrpc-jsonv2": func(base string, hc *http.Client, deep bool) Call {
		c, req := webrpcjsonv2.NewTimelineClient(base, hc), fixture.WebrpcJSONV2Request()
		wantTw, wantCur := fixture.WebrpcJSONV2Response()
		return func(ctx context.Context) error {
			tw, cur, err := c.GetTimeline(ctx, req)
			return checkWebrpc(deep, tw, cur, wantTw, wantCur, err)
		}
	},
	"webrpc-sonic": func(base string, hc *http.Client, deep bool) Call {
		c, req := webrpcsonic.NewTimelineClient(base, hc), fixture.WebrpcSonicRequest()
		wantTw, wantCur := fixture.WebrpcSonicResponse()
		return func(ctx context.Context) error {
			tw, cur, err := c.GetTimeline(ctx, req)
			return checkWebrpc(deep, tw, cur, wantTw, wantCur, err)
		}
	},
	"rest": func(base string, hc *http.Client, deep bool) Call {
		req := fixture.Request()
		return func(ctx context.Context) error {
			body, err := json.Marshal(req)
			if err != nil {
				return err
			}
			b, err := post(ctx, hc, base+"/v1/timeline", "application/json", body)
			if err != nil {
				return err
			}
			var resp restapi.TimelineResponse
			if err := json.Unmarshal(b, &resp); err != nil {
				return err
			}
			return checkRest(deep, &resp)
		}
	},
	"grpc-gateway": func(base string, hc *http.Client, deep bool) Call {
		req := fixture.PBRequest()
		return func(ctx context.Context) error {
			body, err := protojson.Marshal(req)
			if err != nil {
				return err
			}
			b, err := post(ctx, hc, base+"/v1/timeline", "application/json", body)
			if err != nil {
				return err
			}
			var resp pb.TimelineResponse
			if err := protojson.Unmarshal(b, &resp); err != nil {
				return err
			}
			return checkPB(deep, &resp)
		}
	},
	"grpc-web":        grpcWeb(connecthttp.WithCompressors()),
	"connect-grpcweb": grpcWeb(connecthttp.WithCompressors()),
	"connect-json":    connectTarget(connecthttp.WithProtoJSON(), connecthttp.WithCompressors()),
	"connect-proto":   connectTarget(connecthttp.WithCompressors()),
	"twirp-json": func(base string, hc *http.Client, deep bool) Call {
		return timelineCall(pb.NewTimelineJSONClient(base, hc), fixture.PBRequest(), deep)
	},
	"twirp-proto": func(base string, hc *http.Client, deep bool) Call {
		return timelineCall(pb.NewTimelineProtobufClient(base, hc), fixture.PBRequest(), deep)
	},
}

// grpcWeb is shared by grpc-web (Envoy) and connect-grpcweb (native): same client and the same
// (no) protocol-level compressor options, different server. Over Envoy the grpc-web target is still
// driven by the connect-go gRPC-Web client, not by the official grpc-web browser client.
func grpcWeb(opts ...connecthttp.Option) factory {
	return func(base string, hc *http.Client, deep bool) Call {
		client := connect.NewClient(connecthttp.NewTransport(hc, base, append([]connecthttp.Option{connecthttp.WithGRPCWeb()}, opts...)...))
		spec := connect.Spec{StreamType: connect.StreamTypeUnary, Procedure: "/timeline.v1.Timeline/GetTimeline"}
		req := fixture.PBRequest()
		return func(ctx context.Context) error {
			var resp pb.TimelineResponse
			if err := client.CallUnary(ctx, spec, req, &resp); err != nil {
				return err
			}
			return checkPB(deep, &resp)
		}
	}
}

// connectTarget sets no Accept-Encoding itself, so Go's transport negotiates gzip like a browser does.
func connectTarget(opts ...connecthttp.Option) factory {
	return func(base string, hc *http.Client, deep bool) Call {
		c := pbconnect.NewTimelineClient(connect.NewClient(connecthttp.NewTransport(hc, base, opts...)))
		req := fixture.PBRequest()
		return func(ctx context.Context) error {
			resp, err := c.GetTimeline(ctx, req)
			if err != nil {
				return err
			}
			return checkPB(deep, resp)
		}
	}
}

func timelineCall(c pb.Timeline, req *pb.TimelineRequest, deep bool) Call {
	return func(ctx context.Context) error {
		resp, err := c.GetTimeline(ctx, req)
		if err != nil {
			return err
		}
		return checkPB(deep, resp)
	}
}

// Targets lists the supported -target names.
func Targets() []string {
	var n []string
	for k := range targets {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

func checkWebrpc[T any](deep bool, got []T, gotCursor string, want []T, wantCursor string, err error) error {
	if err != nil {
		return err
	}
	if !deep {
		return checkLen(len(got), nil)
	}
	if gotCursor != wantCursor || !reflect.DeepEqual(got, want) {
		return fmt.Errorf("decoded response differs from the fixture")
	}
	return nil
}

func checkRest(deep bool, got *restapi.TimelineResponse) error {
	if deep && !reflect.DeepEqual(got, fixture.Response()) {
		return fmt.Errorf("decoded response differs from the fixture")
	}
	return checkLen(len(got.Tweets), nil)
}

func checkPB(deep bool, got *pb.TimelineResponse) error {
	if deep && !proto.Equal(got, fixture.PBResponse()) {
		return fmt.Errorf("decoded response differs from the fixture")
	}
	return checkLen(len(got.Tweets), nil)
}

func checkLen(n int, err error) error {
	if err != nil {
		return err
	}
	if n != wantTweets {
		return fmt.Errorf("got %d tweets, want %d", n, wantTweets)
	}
	return nil
}

func post(ctx context.Context, hc *http.Client, url, ctype string, body []byte) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", ctype)
	resp, err := hc.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %.200s", resp.StatusCode, b)
	}
	return b, nil
}
