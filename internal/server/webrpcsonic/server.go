// Package webrpcsonic serves the fixture over webrpc-gen -json=sonic.
package webrpcsonic

import (
	"context"
	"net/http"

	"github.com/webrpc/benchmarks/fixture"
	gen "github.com/webrpc/benchmarks/gen/webrpcsonic"
)

type service struct {
	tweets []*gen.Tweet
	cursor string
}

// Handler returns the generated server; the response is built once.
func Handler() http.Handler {
	tweets, cursor := fixture.WebrpcSonicResponse()
	return gen.NewTimelineServer(&service{tweets: tweets, cursor: cursor})
}

func (s *service) GetTimeline(ctx context.Context, req *gen.TimelineRequest) ([]*gen.Tweet, string, error) {
	return s.tweets, s.cursor, nil
}

func (s *service) StreamTimeline(ctx context.Context, req *gen.TimelineRequest, stream gen.StreamTimelineStreamWriter) error {
	return gen.ErrWebrpcInternalError.WithCause(errNotImplemented)
}
