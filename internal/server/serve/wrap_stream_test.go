package serve

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gunzip(t *testing.T, r io.Reader) string {
	t.Helper()
	g, err := gzip.NewReader(r)
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	b, err := io.ReadAll(g)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Streaming handlers flush before writing; the headers sent by that flush must already say gzip.
func TestGzipFlushBeforeWrite(t *testing.T) {
	for _, tc := range []struct{ name, contentType string }{
		{"connect", "application/connect+json"},
		{"grpc-web", "application/grpc-web+proto"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := []string{"\x00\x00\x00\x00\x03abc", "\x00\x00\x00\x00\x02de", "\x80\x00\x00\x00\x00"}
			h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.(http.Flusher).Flush()
				for _, f := range frames {
					io.WriteString(w, f)
					w.(http.Flusher).Flush()
				}
			}))
			req := httptest.NewRequest("POST", "/x", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			if res.Header.Get("Content-Encoding") != "gzip" {
				t.Fatalf("Content-Encoding %q, want gzip; headers %v", res.Header.Get("Content-Encoding"), res.Header)
			}
			if got, want := gunzip(t, res.Body), strings.Join(frames, ""); got != want {
				t.Errorf("body %q, want %q", got, want)
			}
		})
	}
}

func TestGzipQValues(t *testing.T) {
	for _, tc := range []struct {
		accept string
		want   bool
	}{
		{"gzip", true},
		{"GZIP", true},
		{"gzip;q=1", true},
		{"gzip;q=0.5", true},
		{"gzip; q=0.001", true},
		{"gzip;q=0", false},
		{"gzip;q=0.0", false},
		{"gzip;q=0.000", false},
		{"br, gzip;q=0.8", true},
		{"gzip;q=0, br", false},
		{"*", true},
		{"*;q=0", false},
		{"gzip;q=0, *", false},
		{"identity", false},
		{"", false},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		if tc.accept != "" {
			req.Header.Set("Accept-Encoding", tc.accept)
		}
		if got := acceptsGzip(req); got != tc.want {
			t.Errorf("Accept-Encoding %q: got %v, want %v", tc.accept, got, tc.want)
		}
	}
}

func TestGzipVary(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	})
	for _, accept := range []string{"gzip", "", "gzip;q=0"} {
		for _, method := range []string{"GET", "HEAD"} {
			req := httptest.NewRequest(method, "/", nil)
			if accept != "" {
				req.Header.Set("Accept-Encoding", accept)
			}
			rec := httptest.NewRecorder()
			Gzip(api).ServeHTTP(rec, req)
			if vary := rec.Result().Header.Values("Vary"); len(vary) != 1 || vary[0] != "Accept-Encoding" {
				t.Errorf("%s with Accept-Encoding %q: Vary %v, want exactly one Accept-Encoding", method, accept, vary)
			}
		}
	}
}

// A 1xx response is sent before the final one and must not decide whether the body is compressed.
func TestGzipInformationalStatus(t *testing.T) {
	srv := httptest.NewServer(Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</a.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	})))
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	// Setting the header ourselves keeps net/http's transport from decompressing for us.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q after 103, want gzip", res.Header.Get("Content-Encoding"))
	}
	if got := gunzip(t, res.Body); got != `{"ok":true}` {
		t.Errorf("body %q", got)
	}
}

func TestStaticCrossOriginIsolation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := Static(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), dir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/bench/a.js", nil))
	for k, want := range map[string]string{
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Embedder-Policy": "require-corp",
		"Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := rec.Result().Header.Get(k); got != want {
			t.Errorf("%s %q, want %q", k, got, want)
		}
	}
	// API responses are untouched.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/timeline", nil))
	if rec.Result().Header.Get("Cross-Origin-Opener-Policy") != "" {
		t.Error("COOP set on an API path")
	}
}
