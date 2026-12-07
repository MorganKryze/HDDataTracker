<div align="center">

# HDDataTracker

**Des disques durs de plusieurs boutiques, comparés au prix par To livraison comprise.**

[![CI](https://github.com/MorganKryze/HDDataTracker/actions/workflows/ci.yml/badge.svg)](https://github.com/MorganKryze/HDDataTracker/actions/workflows/ci.yml)
[![CodeQL](https://github.com/MorganKryze/HDDataTracker/actions/workflows/codeql.yml/badge.svg)](https://github.com/MorganKryze/HDDataTracker/actions/workflows/codeql.yml)
[![Licence : MIT](https://img.shields.io/badge/licence-MIT-1F4FA8.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Contrat des connecteurs](https://img.shields.io/badge/contrat%20des%20connecteurs-1.0-1B2230.svg)](docs/contract.md)

</div>

Remplacer les disques d'un NAS, c'est comparer des annonces qui ne se ressemblent pas : prix avec ou sans livraison, état noté en texte libre, capacité cachée dans le titre, technologie d'enregistrement rarement donnée.
HDDataTracker ramène ces annonces à une même forme pour les comparer au prix par To et suivre celles qu'on met de côté jusqu'à l'achat.

Chaque boutique passe par un connecteur : un programme indépendant, écrit dans n'importe quel langage, que HDDataTracker lance et dont il valide chaque annonce. Ajouter une boutique ne touche pas au cœur.

> [!NOTE]
> Le projet démarre. Sur `main` aujourd'hui : le contrat des connecteurs, sa vérification et deux modèles. La recherche, la comparaison et le suivi sont en cours (voir la [feuille de route](#feuille-de-route)).

## Ce qui marche aujourd'hui

- **Le [contrat des connecteurs, version 1.0](docs/contract.md)** : opérations `describe`, `search` et `get`, critères en JSON sur stdin, une annonce JSON par ligne sur stdout, codes de sortie.
- **La validation de chaque annonce** : champs obligatoires, montants entiers en centimes, adresses https, texte sans caractère invisible. Une ligne invalide est écartée avec sa raison, les autres sont gardées.
- **Un lanceur borné** : délai par opération, sortie plafonnée, environnement minimal, arrêt du connecteur et de tous ses processus.
- **`hddatatracker connector check`**, qui dit si un connecteur respecte le contrat, et pourquoi pas.
- **Deux modèles de connecteur conformes**, [en Go](connectors/template-go/README.md) et [en Python](connectors/template-python/README.md), sans réseau ni clé.
- **Le hub**, [`hub/index.json`](hub/index.json) : la liste des connecteurs publiés, vide pour l'instant.

## Installer

> [!NOTE]
> Aucune version n'est encore publiée. En attendant la 0.1.0, installer avec Go ou construire depuis les sources (voir « Démarrage rapide »).

### Binaire publié

Chaque version publie sur [GitHub Releases](https://github.com/MorganKryze/HDDataTracker/releases) un binaire pour macOS et Linux, en amd64 et arm64, avec le fichier `SHA256SUMS`. Exemple pour la 0.1.0 sur un Mac Apple Silicon (remplacer `darwin-arm64` par `darwin-amd64`, `linux-amd64` ou `linux-arm64`) :

```sh
v=0.1.0; bin=hddatatracker-darwin-arm64
curl -fsSLO "https://github.com/MorganKryze/HDDataTracker/releases/download/v$v/$bin"
curl -fsSLO "https://github.com/MorganKryze/HDDataTracker/releases/download/v$v/SHA256SUMS"
shasum -a 256 -c SHA256SUMS --ignore-missing
chmod +x "$bin" && sudo mv "$bin" /usr/local/bin/hddatatracker
hddatatracker version
```

`shasum` doit répondre `OK` : sinon, ne pas lancer le binaire. Chaque fichier porte aussi une attestation de provenance, vérifiable avec `gh attestation verify "$bin" --repo MorganKryze/HDDataTracker`.

### Avec Go

Il faut Go dans la version de `go.mod` :

```sh
go install github.com/MorganKryze/HDDataTracker/cmd/hddatatracker@latest
```

Le binaire est écrit dans `$(go env GOPATH)/bin`, et `hddatatracker version` affiche la version installée.

## Démarrage rapide

Il faut Go 1.27 et `make` ; `python3` 3.11 au moins pour le modèle Python.

```sh
git clone https://github.com/MorganKryze/HDDataTracker.git
cd HDDataTracker
make build
./bin/hddatatracker connector check ./connectors/template-python/connector.py
```

```text
describe        OK     template-python 0.1.0, boutique "Boutique d'exemple", contrat 1.0, sans clé
search          OK     annonces valides : 3
get             OK     lecture de "exemple-1"
get id inconnu  OK     code 3 reçu
Verdict : conforme au contrat 1.0
```

La vérification lance chaque opération du contrat dans l'ordre et s'arrête à la première étape ratée, dont elle donne la raison. `--criteria <fichier>` remplace les critères de recherche par défaut ; `make check-templates` vérifie les deux modèles d'un coup.

## Comment marchent les connecteurs

HDDataTracker lance le connecteur sans shell, avec l'opération en premier argument :

| Opération | Entrée (stdin) | Sortie (stdout) | Délai |
| --- | --- | --- | --- |
| `describe` | rien | nom, version, boutique, critères appliqués, variables requises | 10 s |
| `search` | un objet JSON de critères | une annonce JSON par ligne | 60 s |
| `get` | `{"id": "..."}` | une annonce, ou le code 3 si elle a disparu | 20 s |

Tout ce qu'écrit un connecteur est traité comme une entrée non fiable. Un connecteur ne reçoit que les variables d'environnement qu'il déclare, et aucune pour `describe`.
Les champs, les bornes, les codes de sortie et les règles de version sont dans [docs/contract.md](docs/contract.md).

## Écrire son connecteur

1. Copier un modèle, [Go](connectors/template-go/README.md) ou [Python](connectors/template-python/README.md), dans son propre dépôt.
2. Remplacer les annonces d'exemple par l'appel à la boutique.
3. Lancer `hddatatracker connector check` jusqu'au verdict « conforme ».
4. Ouvrir une pull request qui ajoute une entrée à [`hub/index.json`](hub/index.json).

Le guide pas à pas : [docs/connectors.md](docs/connectors.md).

## Documentation

| Besoin | Pages |
| --- | --- |
| Écrire un connecteur | [Écrire un connecteur](docs/connectors.md), [Contrat des connecteurs](docs/contract.md), [modèle Go](connectors/template-go/README.md), [modèle Python](connectors/template-python/README.md) |
| Suivre les versions | [Journal des versions](CHANGELOG.md), [Publier une version](docs/releasing.md) |
| Participer | [Contribuer](CONTRIBUTING.md), [Sécurité](SECURITY.md) |

[docs/README.md](docs/README.md) liste chaque page avec une ligne sur chacune.

## Feuille de route

Rien de ce qui suit n'est encore sur `main`.

| Fonction | État |
| --- | --- |
| Connecteur eBay (API Browse, eBay France) | en cours |
| Recherche : index local des annonces, filtres, prix par To livraison comprise | en cours |
| Interface web locale et API REST sur 127.0.0.1 | prévu |
| Comparaison de configurations de NAS, au prix par To utile | prévu |
| Kanban des annonces suivies, piloté pareil depuis la CLI, l'API et le web | prévu |
| Suivi des prix et indice de fiabilité par modèle | prévu |
| Alertes par ntfy | prévu |

## Contribuer

Issues et pull requests sont bienvenues : [CONTRIBUTING.md](CONTRIBUTING.md) dit comment construire, tester et écrire un commit. Une faille, ou un connecteur au comportement hostile, se signale en privé : voir [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE).

Colophon : conçu et développé avec l'aide de Claude Code.
