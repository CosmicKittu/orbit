VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GO_FLAGS := -trimpath -ldflags "-s -w -X main.version=$(VERSION)"

.PHONY: build web extension go test test-go test-web test-browser clean

build: web go

web: web/node_modules
	cd web && npm run build
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
	cp -r web/out/. internal/webui/dist/

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch web/node_modules

go:
	CGO_ENABLED=0 go build $(GO_FLAGS) -o bin/orbit ./cmd/orbit

test: test-go test-web

extension: extension/node_modules
	cd extension && npm run build

extension/node_modules: extension/package-lock.json
	cd extension && npm ci --no-audit --no-fund
	touch extension/node_modules

test-go:
	go vet ./...
	go test ./...

test-web: web/node_modules extension/node_modules
	cd web && npx tsc --noEmit && npx eslint . && npx vitest run
	cd extension && npm test

# Drives the real binary in a real browser. Needs: make build extension, npx playwright install chromium
test-browser:
	cd web && npx playwright test

clean:
	rm -rf bin web/out web/.next
