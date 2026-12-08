.PHONY: generate-matrix

generate-matrix:
	mkdir -p matrix/rust/src matrix/node/gen matrix/python
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=rust -server -client -out=matrix/rust/src/timeline.gen.rs
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=typescript -server -client -out=matrix/node/gen/timeline.gen.ts
	$(WEBRPC_GEN) -schema=$(SCHEMA) -target=python -server -client -out=matrix/python/timeline_gen.py
