.PHONY: lint build generate schema fixtures test check

# Lint + compile the proto schema.
lint:
	buf lint
	buf build

# Generate language stubs (Go into go/genpb, others into gen/).
generate:
	buf generate

# Derive the JSON Schema from the proto descriptor set (custom generator).
schema:
	mkdir -p build schema
	buf build -o build/descriptor.binpb
	cd go && go run ./cmd/moddef-jsonschema -in ../build/descriptor.binpb -out ../schema/moddef.schema.json

# Rebuild compliance fixtures (golden triples + invalid corpus + manifest).
# Requires generated Go stubs — run `make generate` first on a fresh checkout.
fixtures:
	python3 tools/build_fixtures.py

# Go build + conformance tests (run `make generate` first for go/genpb).
test:
	cd go && go build ./... && go test ./...

# Assert golden fixtures are in canonical text form (ADR-0008).
fmtcheck:
	@for f in fixtures/golden/*/*.moddef.json fixtures/golden/*/*.moddef.yaml; do \
		(cd go && go run ./cmd/moddef fmt --check "../$$f") || exit 1; \
	done

# CI gate: regenerate schema + fixtures and fail if anything drifts.
check: lint
	$(MAKE) schema
	python3 tools/build_fixtures.py --check
	python3 tools/validate_schema.py
	$(MAKE) fmtcheck
	git diff --exit-code -- schema/moddef.schema.json fixtures/
