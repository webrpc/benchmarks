// Command gencert writes certs/cert.pem and certs/key.pem.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/webrpc/benchmarks/internal/certgen"
)

func main() {
	out := flag.String("out", "certs", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := certgen.Write(filepath.Join(*out, "cert.pem"), filepath.Join(*out, "key.pem")); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s/cert.pem and key.pem", *out)
}
