package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/gen/pb"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// Every emitted file must decode back to the Go fixture, or the browser benches compare different payloads.
func TestRoundTrip(t *testing.T) {
	files, err := render()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"request.json", "response.json",
		"request.protojson.json", "response.protojson.json",
		"request.bin", "response.bin",
	}
	if len(files) != len(want) {
		t.Fatalf("emitted %d files, want %d", len(files), len(want))
	}

	// Wire JSON (webrpc and REST): int64 are numbers and zero values are kept.
	var req restapi.TimelineRequest
	var resp restapi.TimelineResponse
	mustUnmarshal(t, files["request.json"], &req)
	mustUnmarshal(t, files["response.json"], &resp)
	if !reflect.DeepEqual(&req, fixture.Request()) {
		t.Error("request.json does not round-trip to fixture.Request()")
	}
	if !reflect.DeepEqual(&resp, fixture.Response()) {
		t.Error("response.json does not round-trip to fixture.Response()")
	}

	// protojson and binary: compare as protobuf messages.
	for _, c := range []struct {
		name string
		want proto.Message
		got  func() proto.Message
	}{
		{"request", fixture.PBRequest(), func() proto.Message { return new(pb.TimelineRequest) }},
		{"response", fixture.PBResponse(), func() proto.Message { return new(pb.TimelineResponse) }},
	} {
		m := c.got()
		if err := protojson.Unmarshal(files[c.name+".protojson.json"], m); err != nil {
			t.Fatalf("%s.protojson.json: %v", c.name, err)
		}
		if !proto.Equal(m, c.want) {
			t.Errorf("%s.protojson.json does not round-trip", c.name)
		}
		m = c.got()
		if err := proto.Unmarshal(files[c.name+".bin"], m); err != nil {
			t.Fatalf("%s.bin: %v", c.name, err)
		}
		if !proto.Equal(m, c.want) {
			t.Errorf("%s.bin does not round-trip", c.name)
		}
	}
}

// The two JSON shapes differ on purpose; the smoke test normalizes exactly these differences.
func TestProtojsonDifferences(t *testing.T) {
	files, err := render()
	if err != nil {
		t.Fatal(err)
	}
	// Wire JSON keeps defaults (excludeReplies:false); protojson omits them.
	if !bytes.Contains(files["request.json"], []byte(`"excludeReplies":false`)) {
		t.Error("request.json should carry the zero-valued excludeReplies")
	}
	if bytes.Contains(files["request.protojson.json"], []byte("excludeReplies")) {
		t.Error("request.protojson.json should omit the default excludeReplies")
	}
	// protojson writes int64 as strings; wire JSON writes numbers.
	if !bytes.Contains(files["response.protojson.json"], []byte(`"followersCount":"`)) {
		t.Error("protojson int64 should be a string")
	}
	if !bytes.Contains(files["response.json"], []byte(`"followersCount":`)) ||
		strings.Contains(string(files["response.json"]), `"followersCount":"`) {
		t.Error("wire JSON int64 should be a number")
	}
}

func mustUnmarshal(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}
