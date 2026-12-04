package fixture

import (
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestSizes(t *testing.T) {
	reqJSON, _ := json.Marshal(Request())
	respJSON, _ := json.Marshal(Response())
	pbReq, _ := proto.Marshal(PBRequest())
	pbResp, _ := proto.Marshal(PBResponse())
	t.Logf("request json=%d pb=%d; response json=%d pb=%d", len(reqJSON), len(pbReq), len(respJSON), len(pbResp))

	if n := len(reqJSON); n < 1024 || n > 2048 {
		t.Errorf("request JSON is %d bytes, want 1-2 KB", n)
	}
	if n := len(respJSON); n < 12*1024 || n > 15*1024 {
		t.Errorf("response JSON is %d bytes, want 12-15 KB", n)
	}
}

func TestDeterministic(t *testing.T) {
	a, _ := json.Marshal(Response())
	b, _ := json.Marshal(Response())
	if string(a) != string(b) {
		t.Fatal("fixture is not stable")
	}
}
