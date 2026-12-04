GO ?= go
BINARY := agy-cliproxyapi-by-refresh-token
BUILD_FLAGS := -trimpath -ldflags="-s -w"

.PHONY: build test release clean

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build $(BUILD_FLAGS) -o dist/$(BINARY) .

test:
	$(GO) test ./...

release:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -o dist/agy-cliproxyapi-darwin-arm64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/agy-cliproxyapi-darwin-amd64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -o dist/agy-cliproxyapi-linux-arm64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/agy-cliproxyapi-linux-amd64 .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/agy-cliproxyapi-windows-amd64.exe .

clean:
	rm -rf dist
