WEBRPC_GEN ?= go tool webrpc-gen
SCHEMA     := schema/timeline.ridl

.PHONY: generate web-deps certs micro bench bench-quick charts clean

web-deps:
	pnpm -C web install --frozen-lockfile

generate: web-deps
	go tool buf generate schema --template schema/buf.gen.yaml
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv1 -json=stdlib -server -client -out=gen/webrpcjsonv1/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv2 -json=v2 -server -client -out=gen/webrpcjsonv2/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcsonic -json=sonic -server -client -out=gen/webrpcsonic/timeline.gen.go
	go tool buf generate schema --template schema/buf.gen.web.yaml
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=typescript -client -out=web/gen/webrpc/timeline.gen.ts
	go run ./cmd/fixturegen -out web/fixture

certs:
	go run ./scripts/gencert -out certs

# Usage: make micro [RUN=results/<run>]. Raw output goes to $(RUN)/micro.txt, else results/micro-<time>.txt.
micro:
	scripts/micro.sh $(RUN)

bench:
	scripts/run.sh

bench-quick:
	scripts/run.sh -quick

# Usage: make charts SUMMARY=results/<run>/summary.json
charts:
	go run ./cmd/charts -summary $(SUMMARY)

clean:
	rm -rf certs bin

