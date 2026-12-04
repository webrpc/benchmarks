package main

import (
	"context"
	"flag"
	"log"

	"github.com/webrpc/benchmarks/internal/server/grpcgateway"
	"github.com/webrpc/benchmarks/internal/server/serve"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	h, stop, err := grpcgateway.New(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer stop()
	f.ListenAndServe(h)
}
