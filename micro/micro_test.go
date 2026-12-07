// Package micro compares encode/decode cost of each JSON library and protobuf: BenchmarkClient* on shared fixture
// types, BenchmarkServer* on what each Go server really decodes and encodes.
package micro

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"

	"github.com/bytedance/sonic"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// Same options as the code webrpc-gen emits for -json=v2 and -json=sonic.
var (
	v2Opts = jsonv2.JoinOptions(
		jsonv1.DefaultOptionsV1(),
		jsonv2.FormatNilSliceAsNull(false),
		jsonv2.FormatNilMapAsNull(false),
	)
	sonicCfg = sonic.Config{
		NoNullSliceOrMap:        true,
		NoValidateJSONMarshaler: true,
		NoValidateJSONSkip:      true,
	}.Froze()
)

type codec struct {
	name      string
	marshal   func(v any) ([]byte, error)
	unmarshal func(b []byte, v any) error
}

var jsonCodecs = []codec{
	{"stdlib-v1", jsonv1.Marshal, jsonv1.Unmarshal},
	{"stdlib-v2",
		func(v any) ([]byte, error) { return jsonv2.Marshal(v, v2Opts) },
		func(b []byte, v any) error { return jsonv2.Unmarshal(b, v, v2Opts) }},
	{"sonic", sonicCfg.Marshal, sonicCfg.Unmarshal},
}

// BenchmarkClientEncode and BenchmarkClientDecode time the libraries on the shared fixture types, the
// request on the way out and the response on the way in, as a client does. The servers run BenchmarkServer*.
func BenchmarkClientEncode(b *testing.B) {
	req, resp := fixture.Request(), fixture.Response()
	for _, c := range jsonCodecs {
		b.Run(c.name+"/request", func(b *testing.B) { encode(b, c.marshal, req) })
		b.Run(c.name+"/response", func(b *testing.B) { encode(b, c.marshal, resp) })
	}
	pbReq, pbResp := fixture.PBRequest(), fixture.PBResponse()
	b.Run("protobuf/request", func(b *testing.B) { encode(b, protoMarshal, pbReq) })
	b.Run("protobuf/response", func(b *testing.B) { encode(b, protoMarshal, pbResp) })
	b.Run("protojson/request", func(b *testing.B) { encode(b, protojsonMarshal, pbReq) })
	b.Run("protojson/response", func(b *testing.B) { encode(b, protojsonMarshal, pbResp) })
}

func BenchmarkClientDecode(b *testing.B) {
	for _, c := range jsonCodecs {
		reqBytes, _ := c.marshal(fixture.Request())
		respBytes, _ := c.marshal(fixture.Response())
		b.Run(c.name+"/request", func(b *testing.B) {
			decode(b, c.unmarshal, reqBytes, func() any { return new(restapi.TimelineRequest) })
		})
		b.Run(c.name+"/response", func(b *testing.B) {
			decode(b, c.unmarshal, respBytes, func() any { return new(restapi.TimelineResponse) })
		})
	}
	pbReq, _ := protoMarshal(fixture.PBRequest())
	pbResp, _ := protoMarshal(fixture.PBResponse())
	b.Run("protobuf/request", func(b *testing.B) {
		decode(b, protoUnmarshal, pbReq, func() any { return new(pb.TimelineRequest) })
	})
	b.Run("protobuf/response", func(b *testing.B) {
		decode(b, protoUnmarshal, pbResp, func() any { return new(pb.TimelineResponse) })
	})
	pjReq, _ := protojsonMarshal(fixture.PBRequest())
	pjResp, _ := protojsonMarshal(fixture.PBResponse())
	b.Run("protojson/request", func(b *testing.B) {
		decode(b, protojsonUnmarshal, pjReq, func() any { return new(pb.TimelineRequest) })
	})
	b.Run("protojson/response", func(b *testing.B) {
		decode(b, protojsonUnmarshal, pjResp, func() any { return new(pb.TimelineResponse) })
	})
}

func encode(b *testing.B, marshal func(any) ([]byte, error), v any) {
	b.ReportAllocs()
	var n int
	for b.Loop() {
		out, err := marshal(v)
		if err != nil {
			b.Fatal(err)
		}
		n = len(out)
	}
	b.SetBytes(int64(n))
}

func decode(b *testing.B, unmarshal func([]byte, any) error, data []byte, newV func() any) {
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := unmarshal(data, newV()); err != nil {
			b.Fatal(err)
		}
	}
}

func protoMarshal(v any) ([]byte, error)       { return proto.Marshal(v.(proto.Message)) }
func protoUnmarshal(b []byte, v any) error     { return proto.Unmarshal(b, v.(proto.Message)) }
func protojsonMarshal(v any) ([]byte, error)   { return protojson.Marshal(v.(proto.Message)) }
func protojsonUnmarshal(b []byte, v any) error { return protojson.Unmarshal(b, v.(proto.Message)) }
