// Command grpc is the plaintext (h2c) gRPC backend that Envoy fronts for grpc-web.
package main

import (
	"flag"
	"log"
	"net"

	"github.com/webrpc/benchmarks/internal/server/grpcbackend"
)

func main() {
	addr := flag.String("addr", ":9090", "listen address")
	flag.Parse()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("grpc listening on %s", ln.Addr())
	log.Fatal(grpcbackend.New().Serve(ln))
}
