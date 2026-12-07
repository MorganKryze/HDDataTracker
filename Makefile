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

# Real proof against the eBay API, run by hand, never in CI. Without a key it stops before any
# call and shows only the length of each variable, never its value.
test-real: build
	@if [ -z "$$EBAY_CLIENT_ID" ] || [ -z "$$EBAY_CLIENT_SECRET" ]; then \
		printf 'real proof not run: EBAY_CLIENT_ID length %d, EBAY_CLIENT_SECRET length %d\n' \
			"$${#EBAY_CLIENT_ID}" "$${#EBAY_CLIENT_SECRET}" >&2; \
		exit 2; \
	fi
	go test -tags real -count=1 -v -run TestRealSearchAndGet ./connectors/ebay
	./bin/hddatatracker connector check ./bin/ebay --criteria connectors/ebay/testdata/real-criteria.json

# Demo without a key: the connector built with the ebaydemo tag talks to the local fake eBay,
# which starts it with EBAY_DEMO_BASE_URL and stops with it. This build has its own placeholder
# credentials and never reads EBAY_CLIENT_ID or EBAY_CLIENT_SECRET: a real key never goes to the
# fake eBay.
ebay-demo: build
	go build -tags ebaydemo -o bin/ebay-demo ./connectors/ebay
	go build -o bin/fakeebay ./connectors/ebay/fakeebay
	./bin/fakeebay ./bin/hddatatracker connector check ./bin/ebay-demo
