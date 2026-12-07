.PHONY: build lint test vuln check-templates dist release-check

# Version injectée dans le binaire, sans le « v » du tag : make dist VERSION=0.1.0.
VERSION ?= dev
# Les plateformes publiées. Pas de Windows : le lanceur repose sur les groupes de processus Unix.
PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64

build:
	go build -o bin/hddatatracker ./cmd/hddatatracker

lint:
	go vet ./... && test -z "$$(gofmt -l .)"

test:
	go test ./...
	cd connectors/template-python && python3 -m unittest

# Version épinglée lancée par go run : un binaire installé, construit avec une autre version de Go,
# échoue sur ce module.
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

# Les deux modèles doivent rester conformes au contrat : la vérification passe par la CLI.
check-templates: build
	go build -o bin/template-go ./connectors/template-go
	./bin/hddatatracker connector check ./bin/template-go
	./bin/hddatatracker connector check ./connectors/template-python/connector.py

# Binaires statiques de chaque plateforme et leurs sommes SHA-256 dans dist/. Le workflow de release
# lance cette même recette : un binaire construit ici est celui que publie le tag.
dist:
	rm -rf dist && mkdir dist
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath \
			-ldflags "-s -w -X main.version=$(VERSION)" \
			-o dist/hddatatracker-$$os-$$arch ./cmd/hddatatracker || exit 1; \
	done
	cd dist && shasum -a 256 hddatatracker-* > SHA256SUMS

# Tout ce qui doit être vrai avant de poser le tag vX.Y.Z : make release-check VERSION=X.Y.Z.
release-check:
	@test "$(VERSION)" != dev || { echo "indiquer la version : make release-check VERSION=X.Y.Z" >&2; exit 1; }
	@test "$$(git branch --show-current)" = main || { echo "une release se coupe depuis main" >&2; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo "l'arbre de travail n'est pas propre" >&2; exit 1; }
	@! git rev-parse -q --verify "refs/tags/v$(VERSION)" >/dev/null || { echo "le tag v$(VERSION) existe déjà" >&2; exit 1; }
	go run ./scripts/release-notes $(VERSION) >/dev/null
	$(MAKE) lint test vuln check-templates
	$(MAKE) dist VERSION=$(VERSION)
	./dist/hddatatracker-$$(go env GOOS)-$$(go env GOARCH) version | grep -q "^hddatatracker $(VERSION) "
	@echo "v$(VERSION) prête : voir docs/releasing.md pour poser le tag"
