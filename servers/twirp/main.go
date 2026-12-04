package main

import (
	"flag"

	"github.com/webrpc/benchmarks/internal/server/serve"
	"github.com/webrpc/benchmarks/internal/server/twirp"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	f.ListenAndServe(twirp.Handler())
}
