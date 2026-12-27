# chiron — build helpers.
#   make build          → dist/chiron (universal macOS binary, frontend embedded) — public build, no tags
#   make build-internal → the same with GO_TAGS=witems (Witems app mode)
#   make linux          → dist/chiron-linux-amd64, dist/chiron-linux-arm64
#   make witems-web     → Module Federation remote into internal/witems/dist (S0-2; used with -tags witems)
#   make test           → go vet + go test without tags and with -tags witems, then frontend typecheck/lint/test
#   make check-public   → the public build without the Witems-only files (build/witems-files.txt)
# Build tags: witems = internal/witems + CHIRON_MODE=witems (without it that mode stops at start-up),
# Any target takes GO_TAGS, e.g. make linux GO_TAGS=witems. The Witems container image (Dockerfile) builds with it.
# npm ci installs the design packages from web/vendor/ — no registry token is needed.
# A release tag (v1.2.3 or v1.2.3-4-gabc) is used as is; a build without one reads dev+<commit> (-dirty when edited).
GIT_DESC := $(shell git describe --tags --always --dirty 2>/dev/null)
VERSION ?= $(if $(GIT_DESC),$(if $(filter v%,$(GIT_DESC)),$(GIT_DESC),dev+$(GIT_DESC)),dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
WEBUI_DIST := internal/webui/dist
WITEMS_DIST := internal/witems/dist
GO_TAGS ?=
INTERNAL_TAGS := witems
TAGS_FLAG = $(if $(GO_TAGS),-tags $(GO_TAGS))

.PHONY: snapshot build build-internal web witems-web go-darwin go-linux linux test check-public clean run release

build: web go-darwin

# Host-mode build (Witems app mode): the binary `make build` made before the build tags. For the Witems app files too:
#   make witems-web build-internal
build-internal:
	$(MAKE) build GO_TAGS=$(INTERNAL_TAGS)

# npm ci prints only errors: deprecation and install-script notices from dev tools looked like a failed
# first build. A real failure still stops make with npm's error.
web:
	cd web && npm ci --no-audit --no-fund --loglevel=error
	find $(WEBUI_DIST) -mindepth 1 ! -name .gitkeep -delete
	cd web && npm run build

# Witems app mode: the Module Federation remote (web/src/witems/mount.tsx, added in S0-2) embedded into internal/witems.
witems-web:
	cd web && npm ci --no-audit --no-fund --loglevel=error
	find $(WITEMS_DIST) -mindepth 1 ! -name .gitkeep -delete
	cd web && npm run build:witems
	@# CSS imported from components would be injected into the shell's <head>, outside the Shadow DOM.
	@if ls $(WITEMS_DIST)/assets/*.css >/dev/null 2>&1; then echo "witems-web: stray CSS files (import CSS in styles/globals.css instead):"; ls $(WITEMS_DIST)/assets/*.css; exit 1; fi
	@# The shell owns the design tokens (@forgen-team/tokens, incl. the accent): the inline sheet must not redeclare them (@forgen-team/postcss-shadow-scope in vite.witems.config.ts).
	@if grep -lE -e '--color-(bg|accent|text|border)[a-z-]*:' -e '--(radius|shadow|font)-[a-z-]+:' $(WITEMS_DIST)/assets/*.js; then echo "witems-web: design-token declarations in the Witems build (the shell provides them)"; exit 1; fi
	@if grep -liE '#(f97316|ea580c|c2410c|fb923c|fff1e6|2a1708)' $(WITEMS_DIST)/assets/*.js; then echo "witems-web: standalone orange accent in the Witems build"; exit 1; fi

# Pure Go (modernc SQLite, no CGO) so both architectures cross-compile anywhere.
go-darwin:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build $(TAGS_FLAG) -trimpath -ldflags '$(LDFLAGS)' -o dist/chiron-darwin-arm64 ./cmd/chiron
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build $(TAGS_FLAG) -trimpath -ldflags '$(LDFLAGS)' -o dist/chiron-darwin-amd64 ./cmd/chiron
	lipo -create -output dist/chiron dist/chiron-darwin-arm64 dist/chiron-darwin-amd64
	@lipo -info dist/chiron
	@ls -lh dist/chiron

go-linux:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(TAGS_FLAG) -trimpath -ldflags '$(LDFLAGS)' -o dist/chiron-linux-amd64 ./cmd/chiron
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(TAGS_FLAG) -trimpath -ldflags '$(LDFLAGS)' -o dist/chiron-linux-arm64 ./cmd/chiron
	@ls -lh dist/chiron-linux-*

linux: web go-linux

# Twice: the public build (no tags) and the internal one (internal/witems and its tests).
test:
	go vet ./...
	go test ./...
	go vet -tags $(INTERNAL_TAGS) ./...
	go test -tags $(INTERNAL_TAGS) ./...
	cd web && npm run typecheck && npm run lint && npm test

# Public build check: deletes build/witems-files.txt in a temporary copy, then web typecheck·lint·test·build
# and go vet·go build without tags (needs web/node_modules).
check-public:
	scripts/check-public-build.sh

# Release archives (no publishing). Docs grow with the project (USE-POLICY.md in stage 6).
# The release is the public build (GO_TAGS empty: no Witems app mode);
# `make release GO_TAGS=…` would archive that build instead.
DOCS := README.md README.ko.md USE-POLICY.md USE-POLICY.ko.md LICENSE
release: build go-linux
	rm -rf dist/release && mkdir -p dist/release
	for t in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do \
		d=dist/release/$$t/chiron-$(VERSION); mkdir -p $$d; \
		cp dist/chiron-$$t $$d/chiron; cp $(DOCS) $$d/; \
		tar -C dist/release/$$t -czf dist/release/chiron-$(VERSION)-$$t.tar.gz chiron-$(VERSION); \
	done
	@ls -lh dist/release/*.tar.gz

# GoReleaser dry run (.goreleaser.yaml): every archive and the Homebrew cask into dist/, nothing published.
# Needs goreleaser v2 (https://goreleaser.com/install/).
snapshot:
	goreleaser release --snapshot --clean

run:
	go run $(TAGS_FLAG) ./cmd/chiron

clean:
	rm -rf dist
	find $(WEBUI_DIST) -mindepth 1 ! -name .gitkeep -delete
