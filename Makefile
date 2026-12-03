BINARY_CLI     := bin/mysqlvault
BINARY_DESKTOP := build/bin/mysqlvault-desktop
VERSION        ?= v1.0.0

.PHONY: all test test-integration build-cli build-desktop package-deb release clean

all: test build-cli build-desktop

test:
	go test -race -v ./...

test-integration:
	go test -tags=integration -v ./internal/integration/...

build-cli:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=$(VERSION)" -o $(BINARY_CLI) ./cmd/mysqlvault

build-desktop:
	cd frontend && npm install && npm run build
	mkdir -p build/bin
	go build -tags "desktop,production,webkit2_41" -ldflags="-s -w -X main.version=$(VERSION)" -o $(BINARY_DESKTOP) ./cmd/mysqlvault-desktop

package-deb:
	chmod +x scripts/package-deb.sh
	./scripts/package-deb.sh $(VERSION)

release:
	chmod +x scripts/package-deb.sh scripts/release.sh
	./scripts/release.sh $(VERSION)

clean:
	rm -rf bin build/bin build/deb frontend/dist dist