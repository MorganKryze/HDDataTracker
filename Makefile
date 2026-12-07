.PHONY: build lint test vuln check-templates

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
