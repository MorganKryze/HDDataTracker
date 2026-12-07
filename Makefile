.PHONY: build lint test vuln check-templates test-real ebay-demo

build:
	go build -o bin/hddatatracker ./cmd/hddatatracker
	go build -o bin/ebay ./connectors/ebay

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

# Épreuve réelle sur l'API eBay, lancée à la main, jamais en CI. Sans clé, elle s'arrête avant
# tout appel et ne montre que la longueur des variables, jamais leur valeur.
# \342\200\257 est l'espace fine insécable (U+202F) écrite en octets pour printf.
test-real: build
	@if [ -z "$$EBAY_CLIENT_ID" ] || [ -z "$$EBAY_CLIENT_SECRET" ]; then \
		printf 'épreuve réelle non lancée\342\200\257: EBAY_CLIENT_ID longueur %d, EBAY_CLIENT_SECRET longueur %d\n' \
			"$${#EBAY_CLIENT_ID}" "$${#EBAY_CLIENT_SECRET}" >&2; \
		exit 2; \
	fi
	go test -tags real -count=1 -v -run TestRealSearchAndGet ./connectors/ebay
	./bin/hddatatracker connector check ./bin/ebay --criteria connectors/ebay/testdata/real-criteria.json

# Démonstration sans clé : le connecteur construit avec le tag ebaydemo parle au faux eBay local,
# qui le lance avec EBAY_DEMO_BASE_URL et s'arrête avec lui. Les identifiants factices remplacent
# ceux de l'environnement : une vraie clé ne part jamais vers le faux eBay.
ebay-demo: build
	go build -tags ebaydemo -o bin/ebay-demo ./connectors/ebay
	go build -o bin/fakeebay ./connectors/ebay/fakeebay
	EBAY_CLIENT_ID=demo EBAY_CLIENT_SECRET=demo ./bin/fakeebay ./bin/hddatatracker connector check ./bin/ebay-demo
