// Package twirp serves the fixture over the generated Twirp server (JSON and protobuf).
package twirp

import (
	"context"
	"net/http"

	"github.com/twitchtv/twirp"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
)

type service struct {
	resp *pb.TimelineResponse
}

// Handler serves the Timeline service; the response is built once.
func Handler() http.Handler {
	return pb.NewTimelineServer(&service{resp: fixture.PBResponse()})
}

func (s *service) GetTimeline(context.Context, *pb.TimelineRequest) (*pb.TimelineResponse, error) {
	return s.resp, nil
}

// Twirp has no server streaming; the benchmark streams are a follow-up.
func (s *service) StreamTimeline(context.Context, *pb.TimelineRequest) (*pb.StreamTimelineResponse, error) {
	return nil, twirp.NewError(twirp.Unimplemented, "StreamTimeline is not implemented")
}
