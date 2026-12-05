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

// render returns every output file by name.
func render() (map[string][]byte, error) {
	files := map[string][]byte{}

	for name, v := range map[string]any{"request.json": fixture.Request(), "response.json": fixture.Response()} {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		files[name] = b
	}

	pbs := map[string]proto.Message{"request": fixture.PBRequest(), "response": fixture.PBResponse()}
	for name, m := range pbs {
		pj, err := protojson.Marshal(m)
		if err != nil {
			return nil, err
		}
		// protojson adds random whitespace on purpose; compact it so the output is byte-stable.
		var buf bytes.Buffer
		if err := json.Compact(&buf, pj); err != nil {
			return nil, err
		}
		files[name+".protojson.json"] = buf.Bytes()

		bin, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			return nil, err
		}
		files[name+".bin"] = bin
	}
	return files, nil
}

func main() {
	out := flag.String("out", "web/fixture", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	files, err := render()
	if err != nil {
		log.Fatal(err)
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
