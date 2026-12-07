package micro

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv1"
	"github.com/webrpc/benchmarks/gen/webrpcjsonv2"
	"github.com/webrpc/benchmarks/gen/webrpcsonic"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// BenchmarkServerDecodeRequest is what each Go server decodes: its own request body into its own generated type.
func BenchmarkServerDecodeRequest(b *testing.B) {
	type v1Req struct {
		Arg0 *webrpcjsonv1.TimelineRequest `json:"req"`
	}
	type v2Req struct {
		Arg0 *webrpcjsonv2.TimelineRequest `json:"req"`
	}
	type sonicReq struct {
		Arg0 *webrpcsonic.TimelineRequest `json:"req"`
	}
	v1Body, _ := jsonv1.Marshal(v1Req{fixture.WebrpcJSONV1Request()})
	v2Body, _ := jsonv2.Marshal(v2Req{fixture.WebrpcJSONV2Request()}, v2Opts)
	sonicBody, _ := sonicCfg.Marshal(sonicReq{fixture.WebrpcSonicRequest()})
	restBody, _ := jsonv1.Marshal(fixture.Request())
	pbJSONBody, _ := protojson.Marshal(fixture.PBRequest())
	pbBody, _ := proto.Marshal(fixture.PBRequest())
	// grpc-gateway and Twirp discard unknown fields; Connect JSON does not.
	lenient := func(b []byte, v any) error {
		return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(b, v.(proto.Message))
	}
	newPB := func() any { return new(pb.TimelineRequest) }
	cases := []struct {
		name string
		body []byte
		dec  func([]byte, any) error
		newV func() any
	}{
		{"webrpc-jsonv1", v1Body, jsonv1.Unmarshal, func() any { return new(v1Req) }},
		{"webrpc-jsonv2", v2Body, func(b []byte, v any) error { return jsonv2.Unmarshal(b, v, v2Opts) }, func() any { return new(v2Req) }},
		{"webrpc-sonic", sonicBody, sonicCfg.Unmarshal, func() any { return new(sonicReq) }},
		{"rest", restBody, jsonv1.Unmarshal, func() any { return new(restapi.TimelineRequest) }},
		{"grpc-gateway", pbJSONBody, lenient, newPB},
		{"twirp-json", pbJSONBody, lenient, newPB},
		{"connect-json", pbJSONBody, protojsonUnmarshal, newPB},
		{"protobuf (connect, twirp, grpc)", pbBody, protoUnmarshal, newPB},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) { decode(b, c.dec, c.body, c.newV) })
	}
}

// BenchmarkServerEncodeResponse is what each Go server encodes: its generated response type, with its own options.
func BenchmarkServerEncodeResponse(b *testing.B) {
	v1Tw, v1Cur := fixture.WebrpcJSONV1Response()
	v2Tw, v2Cur := fixture.WebrpcJSONV2Response()
	sTw, sCur := fixture.WebrpcSonicResponse()
	v1 := struct {
		Ret0 []*webrpcjsonv1.Tweet `json:"tweets"`
		Ret1 string                `json:"nextCursor"`
	}{v1Tw, v1Cur}
	v2 := struct {
		Ret0 []*webrpcjsonv2.Tweet `json:"tweets"`
		Ret1 string                `json:"nextCursor"`
	}{v2Tw, v2Cur}
	sn := struct {
		Ret0 []*webrpcsonic.Tweet `json:"tweets"`
		Ret1 string               `json:"nextCursor"`
	}{sTw, sCur}
	twirpJSON := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}
	b.Run("webrpc-jsonv1", func(b *testing.B) { encode(b, jsonv1.Marshal, v1) })
	b.Run("webrpc-jsonv2", func(b *testing.B) {
		encode(b, func(v any) ([]byte, error) { return jsonv2.Marshal(v, v2Opts) }, v2)
	})
	b.Run("webrpc-sonic", func(b *testing.B) { encode(b, sonicCfg.Marshal, sn) })
	b.Run("rest", func(b *testing.B) { encode(b, jsonv1.Marshal, fixture.Response()) })
	b.Run("twirp-json", func(b *testing.B) {
		encode(b, func(v any) ([]byte, error) { return twirpJSON.Marshal(v.(proto.Message)) }, fixture.PBResponse())
	})
	b.Run("protojson (grpc-gateway, connect-json)", func(b *testing.B) { encode(b, protojsonMarshal, fixture.PBResponse()) })
	b.Run("protobuf (connect, twirp, grpc)", func(b *testing.B) { encode(b, protoMarshal, fixture.PBResponse()) })
}
