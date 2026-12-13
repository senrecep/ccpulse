.PHONY: build test lint preview schema

build:
	go build -trimpath -o ccpulse .

test:
	go test -race ./...

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...

preview: build
	./ccpulse preview --columns 120
	./ccpulse preview --columns 60

# Regenerate schema/config.schema.json and examples/config.default.json.
schema:
	UPDATE=1 go test ./internal/config -run TestGoldenFiles
