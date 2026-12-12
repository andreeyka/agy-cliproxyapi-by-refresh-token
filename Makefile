GO ?= go
GORELEASER ?= goreleaser
BINARY := agygate
BUILD_FLAGS := -trimpath -ldflags="-s -w"

.PHONY: build test release snapshot verify-packages clean

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build $(BUILD_FLAGS) -o dist/$(BINARY) .

test:
	$(GO) test ./...

# Keep the previous local entry point. Only the tag workflow publishes.
release: snapshot

snapshot:
	$(GORELEASER) check
	$(GORELEASER) release --snapshot --clean

verify-packages: snapshot
	bash scripts/verify-packages.sh

clean:
	rm -rf dist
