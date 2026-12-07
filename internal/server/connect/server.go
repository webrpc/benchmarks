// Package connect serves the fixture over connect-go: Connect, gRPC and gRPC-Web on one handler.
package connect

import (
	"context"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/gen/pb/pbconnect"
)

type service struct {
	pbconnect.UnimplementedTimelineHandler
	resp *pb.TimelineResponse
}

// Handler serves the Timeline service; the response is built once.
func Handler() http.Handler {
	srv := connect.NewServer()
	pbconnect.RegisterTimelineHandler(srv, &service{resp: fixture.PBResponse()})
	mux := http.NewServeMux()
	// Protocol-level compression stays off; the -gzip HTTP wrapper compresses for every contender alike.
	connecthttp.Mount(mux, srv, connecthttp.WithCompressors())
	return mux
}

func (s *service) GetTimeline(context.Context, *pb.TimelineRequest) (*pb.TimelineResponse, error) {
	return s.resp, nil
}
