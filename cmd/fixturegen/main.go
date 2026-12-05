// Command fixturegen writes the shared fixture as files for the browser bench.
//
// request.json/response.json are the webrpc and REST wire JSON; the *.protojson.json
// pair is the protojson shape used by grpc-gateway, Connect and Twirp; *.bin is protobuf.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
)

func main() {
	out := flag.String("out", "web/fixture", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}

	for name, v := range map[string]any{"request.json": fixture.Request(), "response.json": fixture.Response()} {
		b, err := json.Marshal(v)
		if err != nil {
			log.Fatal(err)
		}
		write(name, b)
	}

	pbs := map[string]proto.Message{"request": fixture.PBRequest(), "response": fixture.PBResponse()}
	for name, m := range pbs {
		pj, err := protojson.Marshal(m)
		if err != nil {
			log.Fatal(err)
		}
		// protojson adds random whitespace on purpose; compact it so the output is byte-stable.
		var buf bytes.Buffer
		if err := json.Compact(&buf, pj); err != nil {
			log.Fatal(err)
		}
		write(name+".protojson.json", buf.Bytes())

		bin, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			log.Fatal(err)
		}
		write(name+".bin", bin)
	}
}
