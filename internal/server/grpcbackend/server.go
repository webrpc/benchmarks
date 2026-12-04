// Package grpcbackend is the plain gRPC service behind Envoy and grpc-gateway.
package grpcbackend

import (
	"context"

	"google.golang.org/grpc"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
)

type service struct {
	pb.UnimplementedTimelineServer
	resp *pb.TimelineResponse
}

// New returns a gRPC server with the Timeline service; the response is built once.
func New() *grpc.Server {
	srv := grpc.NewServer()
	pb.RegisterTimelineServer(srv, &service{resp: fixture.PBResponse()})
	return srv
}

func (s *service) GetTimeline(context.Context, *pb.TimelineRequest) (*pb.TimelineResponse, error) {
	return s.resp, nil
}
