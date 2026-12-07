# Changelog

Ce qui change d'une version de HDDataTracker à la suivante, la plus récente en tête. Le format suit [Keep a Changelog](https://keepachangelog.com/fr/1.1.0/) et les versions suivent [Semantic Versioning](https://semver.org/lang/fr/). La GitHub Release de chaque tag reprend la section de sa version, telle qu'écrite ici.

## Versions

HDDataTracker et le contrat des connecteurs ont chacun leur numéro.

- HDDataTracker suit SemVer, avec des tags `vX.Y.Z`. Un tag `vX.Y.Z-rc.N` est une pré-version : sa GitHub Release est marquée comme telle et reprend la section `X.Y.Z`. Tant que la majeure vaut 0, une mineure peut casser l'usage de la ligne de commande.
- Le contrat des connecteurs a sa propre version, `MAJEURE.MINEURE`, décrite dans [docs/contract.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/contract.md). Chaque section de version ci-dessous dit quel contrat parle ce cœur. Une mineure du contrat demande au moins une mineure de HDDataTracker ; une majeure du contrat demande une majeure de HDDataTracker, dès la 1.0.

## [Unreleased]

Contrat des connecteurs : 1.0.

### Ajouté

- Le contrat des connecteurs, version 1.0, dans [docs/contract.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/contract.md) : un connecteur est un programme indépendant, dans n'importe quel langage, qui répond à `describe`, `search` et `get`, une annonce JSON par ligne, avec des codes de sortie et des bornes fixés.
- Le paquet Go `contract`, qui lit et valide la description d'un connecteur, ses critères et ses annonces, et refuse en français, en nommant le champ fautif, tout ce qui sort du contrat.
- Un lanceur borné : délai par opération, taille et nombre de lignes plafonnés, environnement réduit aux variables que le connecteur déclare sous son préfixe, arrêt de tout le groupe de processus à l'expiration ou sur un signal.
- La commande `hddatatracker connector check <chemin>`, qui passe un connecteur par chaque opération du contrat et rend un verdict. L'option `--criteria` lit les critères dans un fichier JSON. Elle sort avec 0 si le connecteur est conforme, 1 sinon, 130 si elle est interrompue.
- La commande `hddatatracker version`, qui affiche la version de HDDataTracker et celle du contrat. Un binaire installé par `go install` affiche la version de son module.
- Deux modèles de connecteur conformes, sans réseau ni clé : en Go, et en Python 3.11 ou plus avec la seule bibliothèque standard.
- L'index du hub, `hub/index.json`, au format 1 : la liste des connecteurs connus, lue comme une donnée.
- La ligne de commande en français : aide, options, erreurs et commandes inconnues.
- La CI (Go et Python), CodeQL et Dependabot ; `make check-templates` vérifie les deux modèles avec la ligne de commande.
- La publication des versions : `make dist` construit les binaires de darwin et linux, en amd64 et arm64, avec leur `SHA256SUMS` ; `make release-check` vérifie une version avant son tag ; un tag `vX.Y.Z` publie la GitHub Release avec ses binaires, leurs sommes et une attestation de provenance. [docs/releasing.md](https://github.com/MorganKryze/HDDataTracker/blob/main/docs/releasing.md) décrit les étapes.

[Unreleased]: https://github.com/MorganKryze/HDDataTracker/commits/main
