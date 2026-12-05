package serve

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestGzipAndStatic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("static"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pre" {
			w.Header().Set("Content-Encoding", "br")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	})
	h := Gzip(Static(api, dir))

	get := func(path string, acceptGzip bool) *http.Response {
		req := httptest.NewRequest("GET", path, nil)
		if acceptGzip {
			req.Header.Set("Accept-Encoding", "gzip")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}
	body := func(r *http.Response) string {
		var rd io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			g, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			rd = g
		}
		b, _ := io.ReadAll(rd)
		return string(b)
	}

	if r := get("/api", true); r.Header.Get("Content-Encoding") != "gzip" || body(r) != `{"ok":true}` {
		t.Errorf("api not gzipped: %v", r.Header)
	}
	if r := get("/api", false); r.Header.Get("Content-Encoding") != "" || body(r) != `{"ok":true}` {
		t.Errorf("api gzipped without Accept-Encoding: %v", r.Header)
	}
	if r := get("/pre", true); r.Header.Get("Content-Encoding") != "br" {
		t.Errorf("existing Content-Encoding overwritten: %v", r.Header)
	}
	if r := get("/bench/a.txt", true); body(r) != "static" {
		t.Errorf("static file not served")
	}
}
