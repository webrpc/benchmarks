package main

import (
	"flag"

	"github.com/webrpc/benchmarks/internal/server/connect"
	"github.com/webrpc/benchmarks/internal/server/serve"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	f.ListenAndServe(connect.Handler())
}
