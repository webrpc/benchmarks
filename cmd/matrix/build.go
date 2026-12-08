package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/webrpc/benchmarks/fixture"
)

// build compiles every host and driver once, before any run starts.
func (e *env) build() error {
	steps := []struct {
		dir  string
		args []string
	}{
		{e.root, []string{"go", "build", "-o", "bin/webrpc-sonic", "./servers/webrpc-sonic"}},
		{e.root, []string{"go", "build", "-o", "bin/loadgen", "./cmd/loadgen"}},
		{e.root, []string{"go", "build", "-o", "bin/matrix-go-client", "./matrix/go/client"}},
		{e.root, []string{"cargo", "build", "--release", "--manifest-path", "matrix/rust/Cargo.toml", "--bins"}},
		{filepath.Join(e.root, "matrix", "node"), []string{"node", "build.mjs"}},
	}
	for _, s := range steps {
		cmd := exec.CommandContext(e.ctx, s.args[0], s.args[1:]...)
		cmd.Dir = s.dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("build `%s`: %v\n%s", strings.Join(s.args, " "), err, tail(out, 15))
		}
	}
	for _, p := range []string{
		"matrix/rust/target/release/server",
		"matrix/rust/target/release/client",
		"matrix/node/dist/server.js",
		"matrix/node/dist/client.js",
		"matrix/python/.venv/bin/python",
		"matrix/python/server.py",
		"matrix/python/client.py",
		"web/dist/bench.html",
		"web/runner.mjs",
	} {
		if _, err := os.Stat(filepath.Join(e.root, p)); err != nil {
			return fmt.Errorf("missing %s after build (python venv or web build not set up?): %v", p, err)
		}
	}
	return nil
}

// buildRequest encodes the fixture request as the {"req": {...}} body every host expects.
func (e *env) buildRequest() error {
	body, err := json.Marshal(struct {
		Req any `json:"req"`
	}{fixture.Request()})
	if err != nil {
		return fmt.Errorf("encode fixture request: %w", err)
	}
	e.reqBody = body
	return nil
}
