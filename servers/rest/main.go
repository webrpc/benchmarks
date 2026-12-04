package main

import (
	"flag"

	"github.com/webrpc/benchmarks/internal/server/rest"
	"github.com/webrpc/benchmarks/internal/server/serve"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	f.ListenAndServe(rest.Handler())
}
