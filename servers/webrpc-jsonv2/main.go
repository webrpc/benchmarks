package main

import (
	"flag"

	"github.com/webrpc/benchmarks/internal/server/serve"
	"github.com/webrpc/benchmarks/internal/server/webrpcjsonv2"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	f.ListenAndServe(webrpcjsonv2.Handler())
}
