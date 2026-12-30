VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
REPO    ?= icyberon/relay
PREFIX  ?= $(HOME)/.local/bin

LDFLAGS := -s -w \
  -X github.com/icyberon/relay/internal/buildinfo.Version=$(VERSION) \
  -X github.com/icyberon/relay/internal/buildinfo.Commit=$(COMMIT) \
  -X github.com/icyberon/relay/internal/buildinfo.Date=$(DATE) \
  -X github.com/icyberon/relay/internal/buildinfo.Repo=$(REPO)

.PHONY: build test install install-app snapshot

build:
	go build -ldflags "$(LDFLAGS)" -o bin/relay ./cmd/relay

test:
	go vet ./...
	go test -race ./...

install: build
	mkdir -p $(PREFIX)
	install -m 0755 bin/relay $(PREFIX)/relay
	$(PREFIX)/relay skills update --include-detected
	$(PREFIX)/relay desktop install

install-app: build
	bin/relay desktop install

snapshot:
	rm -rf dist && mkdir -p dist
	@for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64; do \
		os=$${target%/*}; arch=$${target#*/}; \
		stage=dist/stage_$${os}_$${arch}; mkdir -p $$stage; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o $$stage/relay ./cmd/relay; \
		cp README.md $$stage/; \
		tar -C $$stage -czf dist/relay_$(patsubst v%,%,$(VERSION))_$${os}_$${arch}.tar.gz relay README.md; \
		rm -rf $$stage; \
	done
	cd dist && (command -v sha256sum >/dev/null && sha256sum relay_*.tar.gz > checksums.txt || shasum -a 256 relay_*.tar.gz > checksums.txt)
	@ls -la dist
