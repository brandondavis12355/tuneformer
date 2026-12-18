.PHONY: build test
build:
	go build -ldflags "-X main.version=$$(git describe --tags --always --dirty 2>/dev/null || echo dev)" -o tuneformer .
test:
	go vet ./... && go test ./...
