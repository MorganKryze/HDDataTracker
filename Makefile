.PHONY: build lint test vuln check-templates dist release-check

# Version stamped into the binary, without the tag's "v": make dist VERSION=0.1.0.
VERSION ?= dev
# The released platforms. No Windows: the runner relies on Unix process groups.
PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64

build:
	go build -o bin/hddatatracker ./cmd/hddatatracker

lint:
	go vet ./... && test -z "$$(gofmt -l .)"

test:
	go test ./...
	cd connectors/template-python && python3 -m unittest

# Pinned version run through go run: an installed binary, built with another Go version, fails on
# this module.
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

# Both templates must keep conforming to the contract: the check goes through the CLI.
check-templates: build
	go build -o bin/template-go ./connectors/template-go
	./bin/hddatatracker connector check ./bin/template-go
	./bin/hddatatracker connector check ./connectors/template-python/connector.py

# Static binaries for each platform and their SHA-256 sums in dist/. The release workflow runs this
# same recipe: a binary built here is the one the tag publishes.
dist:
	rm -rf dist && mkdir dist
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath \
			-ldflags "-s -w -X main.version=$(VERSION)" \
			-o dist/hddatatracker-$$os-$$arch ./cmd/hddatatracker || exit 1; \
	done
	cd dist && shasum -a 256 hddatatracker-* > SHA256SUMS

# Everything that must hold before tagging vX.Y.Z: make release-check VERSION=X.Y.Z.
release-check:
	@test "$(VERSION)" != dev || { echo "give the version: make release-check VERSION=X.Y.Z" >&2; exit 1; }
	@test "$$(git branch --show-current)" = main || { echo "a release is cut from main" >&2; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo "the working tree is not clean" >&2; exit 1; }
	@! git rev-parse -q --verify "refs/tags/v$(VERSION)" >/dev/null || { echo "the tag v$(VERSION) already exists" >&2; exit 1; }
	go run ./scripts/release-notes $(VERSION) >/dev/null
	$(MAKE) lint test vuln check-templates
	$(MAKE) dist VERSION=$(VERSION)
	./dist/hddatatracker-$$(go env GOOS)-$$(go env GOARCH) version | grep -q "^hddatatracker $(VERSION) "
	@echo "v$(VERSION) is ready: see docs/releasing.md to tag it"
