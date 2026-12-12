GO ?= go
BINARY := agygate
BUILD_FLAGS := -trimpath -ldflags="-s -w"

.PHONY: build test release clean

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build $(BUILD_FLAGS) -o dist/$(BINARY) .

test:
	$(GO) test ./...

release:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -o dist/darwin-arm64/$(BINARY) .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/darwin-amd64/$(BINARY) .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -o dist/linux-arm64/$(BINARY) .
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/linux-amd64/$(BINARY) .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -o dist/windows-amd64/$(BINARY).exe .

clean:
	rm -rf dist
