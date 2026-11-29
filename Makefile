VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
MODULE  := github.com/agentslot-ai/cli
LDFLAGS := -s -w -X $(MODULE)/internal/cli.Version=$(VERSION)
TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

.PHONY: build vet test dist clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o agentslot ./cmd/agentslot

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

dist:
	@rm -rf dist && mkdir -p dist
	@set -euo pipefail; \
	for target in $(TARGETS); do \
		os="$${target%/*}"; \
		arch="$${target#*/}"; \
		ext=""; \
		[ "$$os" = "windows" ] && ext=".exe"; \
		stage="dist/stage-$${os}-$${arch}"; \
		mkdir -p "$$stage"; \
		echo "Building agentslot ($$os/$$arch, version=$(VERSION))..."; \
		CGO_ENABLED=0 GOOS="$$os" GOARCH="$$arch" go build -trimpath -ldflags "$(LDFLAGS)" -o "$$stage/agentslot$$ext" ./cmd/agentslot; \
		chmod 755 "$$stage/agentslot$$ext"; \
		if [ "$$os" = "darwin" ] && command -v codesign >/dev/null 2>&1; then \
			codesign --force --sign - "$$stage/agentslot" >/dev/null 2>&1 || true; \
		fi; \
		if [ "$$os" = "windows" ]; then \
			(cd "$$stage" && zip -q -r "../agentslot-$${os}-$${arch}.zip" .); \
		else \
			COPYFILE_DISABLE=1 tar -czf "dist/agentslot-$${os}-$${arch}.tar.gz" -C "$$stage" .; \
		fi; \
		rm -rf "$$stage"; \
	done; \
	(cd dist && : > SHA256SUMS && for f in *.tar.gz *.zip; do \
		if command -v sha256sum >/dev/null 2>&1; then \
			sha256sum "$$f" >> SHA256SUMS; \
		else \
			shasum -a 256 "$$f" >> SHA256SUMS; \
		fi; \
	done && cat SHA256SUMS)

clean:
	rm -rf dist agentslot agentslot.exe
