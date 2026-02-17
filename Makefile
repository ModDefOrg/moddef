.PHONY: lint build generate schema check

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

# CI gate: regenerate the schema and fail if it drifts from the committed copy.
check: lint
	$(MAKE) schema
	git diff --exit-code -- schema/moddef.schema.json
