WEBRPC_GEN ?= go tool webrpc-gen
SCHEMA     := schema/timeline.ridl

.PHONY: generate certs micro bench bench-quick charts clean

generate:
	go tool buf generate schema --template schema/buf.gen.yaml
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv1 -json=stdlib -server -client -out=gen/webrpcjsonv1/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv2 -json=v2 -server -client -out=gen/webrpcjsonv2/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcsonic -json=sonic -server -client -out=gen/webrpcsonic/timeline.gen.go

certs:
	go run ./scripts/gencert -out certs

micro:
	go test -run '^$$' -bench . -benchmem ./micro

bench:
	scripts/run.sh

bench-quick:
	scripts/run.sh -quick

# Usage: make charts SUMMARY=results/<run>/summary.json
charts:
	go run ./cmd/charts -summary $(SUMMARY)

clean:
	rm -rf certs bin
