// Package rest is the hand-written net/http + encoding/json contender.
package rest

import (
	"encoding/json"
	"net/http"

	"github.com/webrpc/benchmarks/fixture"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// Handler serves POST /v1/timeline; the response is built once.
func Handler() http.Handler {
	resp := fixture.Response()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/timeline", func(w http.ResponseWriter, r *http.Request) {
		var req restapi.TimelineRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	return mux
}
