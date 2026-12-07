# HDDataTracker

HDDataTracker cherche des disques durs dans plusieurs boutiques, compare les annonces au prix par To, livraison comprise, et suit celles qu'on met de côté jusqu'à l'achat.
Chaque boutique passe par un connecteur : un programme indépendant, écrit dans n'importe quel langage, que le cœur lance et dont il valide chaque annonce.
Le contrat entre le cœur et les connecteurs est versionné et documenté dans [docs/contract.md](docs/contract.md).

## Construire

Il faut Go (la version de `go.mod`) et `make` :

```sh
make build
```

Le binaire est écrit dans `bin/hddatatracker`.

## Vérifier un connecteur

```sh
./bin/hddatatracker connector check <chemin>
```

La commande lance le connecteur sur chaque opération du contrat (`describe`, `search`, `get`, puis `get` d'un id inconnu) et termine par un verdict : `conforme au contrat 1.0` ou `non conforme au contrat 1.0`. Elle s'arrête à la première étape ratée et en donne la raison.

## eBay connector

The repository ships an eBay France connector, built by `make build` into `bin/ebay`. It reads listings through the official Browse API and needs an eBay key, read from `EBAY_CLIENT_ID` and `EBAY_CLIENT_SECRET`. [Its README](connectors/ebay/README.md) covers how to create the key and how to run the real proof, `make test-real`.

## Écrire un connecteur

Deux modèles conformes servent de point de départ, sans réseau ni clé :

- [en Go](connectors/template-go/README.md) ;
- [en Python](connectors/template-python/README.md), bibliothèque standard seule, Python 3.11 au moins.

`make check-templates` vérifie les deux contre le contrat ; il faut `python3` pour le modèle Python.
