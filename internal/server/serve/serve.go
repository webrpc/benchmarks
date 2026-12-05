// Package serve runs an http.Handler on one of the two benchmark transports.
package serve

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/webrpc/benchmarks/internal/prof"
)

const (
	HTTP1 = "http1"
	H2TLS = "h2tls"
)

// Flags are the common flags of every browser-facing server.
type Flags struct {
	Addr      string
	Transport string
	Cert, Key string
	Prof      *prof.Flags
	Gzip      bool
	Static    string
}

// RegisterFlags adds -addr, -transport, -cert and -key to the default flag set.
func RegisterFlags(defaultAddr string) *Flags {
	f := &Flags{Prof: prof.Register()}
	flag.StringVar(&f.Addr, "addr", defaultAddr, "listen address")
	flag.StringVar(&f.Transport, "transport", HTTP1, "http1 (cleartext HTTP/1.1) or h2tls (HTTP/2 over TLS 1.3)")
	flag.StringVar(&f.Cert, "cert", "certs/cert.pem", "TLS certificate (h2tls)")
	flag.StringVar(&f.Key, "key", "certs/key.pem", "TLS key (h2tls)")
	flag.BoolVar(&f.Gzip, "gzip", false, "gzip responses to clients that send Accept-Encoding: gzip")
	flag.StringVar(&f.Static, "static", "", "directory served under /bench/ on the API origin (no CORS)")
	return f
}

// New builds an http.Server limited to the protocols of the transport.
func New(h http.Handler, transport string) (*http.Server, error) {
	srv := &http.Server{Handler: h, Protocols: new(http.Protocols)}
	switch transport {
	case HTTP1:
		srv.Protocols.SetHTTP1(true)
	case H2TLS:
		srv.Protocols.SetHTTP2(true)
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	default:
		return nil, fmt.Errorf("unknown transport %q", transport)
	}
	return srv, nil
}

// Serve blocks serving srv on ln.
func Serve(srv *http.Server, ln net.Listener, transport, cert, key string) error {
	if transport == H2TLS {
		return srv.ServeTLS(ln, cert, key)
	}
	return srv.Serve(ln)
}

// Wrap adds the optional -static and -gzip layers; with neither flag it returns h unchanged.
func (f *Flags) Wrap(h http.Handler) http.Handler {
	if f.Static != "" {
		h = Static(h, f.Static)
	}
	if f.Gzip {
		h = Gzip(h)
	}
	return h
}

// ListenAndServe is what each main.go calls.
func (f *Flags) ListenAndServe(h http.Handler) {
	srv, err := New(f.Wrap(h), f.Transport)
	if err != nil {
		log.Fatal(err)
	}
	ln, err := net.Listen("tcp", f.Addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s (%s)", ln.Addr(), f.Transport)
	if f.Prof.CPU != "" || f.Prof.Mem != "" {
		stop := f.Prof.Start()
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sig
			stop()
			os.Exit(0)
		}()
	}
	log.Fatal(Serve(srv, ln, f.Transport, f.Cert, f.Key))
}
