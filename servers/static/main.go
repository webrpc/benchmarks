// Command static serves web/dist under /bench/ with COOP/COEP/CORP headers; Envoy routes /bench/ here.
package main

import (
	"flag"
	"net/http"

	"github.com/webrpc/benchmarks/internal/server/serve"
)

func main() {
	f := serve.RegisterFlags(":8080")
	flag.Parse()
	if f.Static == "" {
		f.Static = "web/dist"
	}
	f.ListenAndServe(http.NotFoundHandler())
}
