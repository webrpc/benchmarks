WEBRPC_GEN ?= go tool webrpc-gen
SCHEMA     := schema/timeline.ridl

.PHONY: generate certs micro bench clean

generate:
	go tool buf generate
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv1 -json=stdlib -server -client -out=gen/webrpcjsonv1/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv2 -json=v2 -server -client -out=gen/webrpcjsonv2/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcsonic -json=sonic -server -client -out=gen/webrpcsonic/timeline.gen.go

certs:
	go run ./scripts/gencert -out certs

micro:
	go test -run '^$$' -bench . -benchmem ./micro

# TODO: filled in by the runner step (scripts/run.sh).
bench:
	@echo "bench: not implemented yet" && exit 1

clean:
	rm -rf certs bin
