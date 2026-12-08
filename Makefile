WEBRPC_GEN ?= go tool webrpc-gen
SCHEMA     := schema/timeline.ridl

.PHONY: generate web-deps web-build setup certs micro bench bench-quick charts matrix clean

web-deps:
	pnpm -C web install --frozen-lockfile

generate: web-deps
	go tool buf generate schema --template schema/buf.gen.yaml
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv1 -json=stdlib -server -client -out=gen/webrpcjsonv1/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcjsonv2 -json=v2 -server -client -out=gen/webrpcjsonv2/timeline.gen.go
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=golang -pkg=webrpcsonic -json=sonic -server -client -out=gen/webrpcsonic/timeline.gen.go
	go tool buf generate schema --template schema/buf.gen.web.yaml
	web/tools/openapi/node_modules/.bin/swagger2openapi gen/openapi/timeline.swagger.json -o gen/openapi/timeline.openapi.json
	web/tools/openapi/node_modules/.bin/openapi-typescript gen/openapi/timeline.openapi.json -o web/gen/openapi/timeline.ts
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=typescript -client -out=web/gen/webrpc/timeline.gen.ts
	go run ./cmd/fixturegen -out web/fixture
	$(MAKE) generate-matrix

web-build: web-deps
	pnpm -C web build

# One-time setup on a clean machine; also needs Go, Node, pnpm and Envoy on PATH.
setup: web-deps certs
	pnpm -C web exec playwright install chromium

certs:
	go run ./scripts/gencert -out certs

# Usage: make micro [RUN=results/<run>]. Raw output goes to $(RUN)/micro.txt, else results/micro-<time>.txt.
micro:
	scripts/micro.sh $(RUN)

# Usage: make bench [ARGS="-browser=false -skip-grpc-web"]. web/dist is rebuilt first so it is never stale.
ARGS ?=
bench: web-build
	scripts/run.sh $(ARGS)

bench-quick: web-build
	scripts/run.sh -quick $(ARGS)

# Usage: make charts SUMMARY=results/<run>/summary.json
charts:
	go run ./cmd/charts -summary $(SUMMARY)

# Usage: make matrix [ARGS=-quick]. webrpc-only language matrix; writes results/<run>/matrix.{json,md}.
# Needs web/dist from `make web-build`; the orchestrator checks it exists.
matrix:
	go run ./cmd/matrix $(ARGS)

clean:
	rm -rf certs bin

include matrix/gen.mk
