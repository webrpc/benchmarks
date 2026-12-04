// Package grpcgateway runs grpc-gateway and its gRPC backend in one process.
package grpcgateway

import (
	"context"
	"net"
	"net/http"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/internal/server/grpcbackend"
)

// New starts the gRPC backend on a loopback port and returns the gateway mux.
// The returned func stops the backend.
func New(ctx context.Context) (http.Handler, func(), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	backend := grpcbackend.New()
	go backend.Serve(ln)

	mux := runtime.NewServeMux()
	opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	if err := pb.RegisterTimelineHandlerFromEndpoint(ctx, mux, ln.Addr().String(), opts); err != nil {
		backend.Stop()
		return nil, nil, err
	}
	return mux, backend.Stop, nil
}
