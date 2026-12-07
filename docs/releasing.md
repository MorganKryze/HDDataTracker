# Publier une version

Une version de HDDataTracker est un tag `vX.Y.Z` posé sur `main`. Le tag lance le workflow [release](../.github/workflows/release.yml), qui publie la GitHub Release : notes reprises du [CHANGELOG](../CHANGELOG.md), un binaire par plateforme, leurs sommes `SHA256SUMS` et une attestation de provenance.

## Deux numéros

- **HDDataTracker** suit SemVer. Le binaire porte sa version, injectée au build par `-ldflags "-X main.version=X.Y.Z"` (sans le `v`). Un binaire installé par `go install` affiche la version de son module ; un build local, la version que Go déduit du commit.
- **Le contrat des connecteurs** a sa propre version, `MAJEURE.MINEURE`, dans `contract.Version` et en tête de [docs/contract.md](contract.md). Un connecteur déclare la version qu'il parle dans le champ `contract` de sa réponse à `describe` : le modèle Go reprend `contract.Version`, le modèle Python la constante `CONTRACT`. Le cœur accepte toute mineure de sa majeure et refuse une autre majeure en nommant les deux.

`hddatatracker version` affiche les deux : `hddatatracker 0.1.0 (contrat 1.0)`.

Les deux numéros bougent ensemble dans un seul sens :

| Changement du contrat | Version de HDDataTracker |
| --- | --- |
| aucun | selon le reste des changements |
| mineure (`1.0` vers `1.1`) : champs facultatifs ajoutés | au moins une mineure |
| majeure (`1.x` vers `2.0`) : incompatible | une majeure (une mineure tant que HDDataTracker est en 0.x) |

Chaque section du CHANGELOG commence par le contrat que parle la version, par exemple `Contrat des connecteurs : 1.0.` Un changement de contrat est aussi daté dans l'historique de [docs/contract.md](contract.md#historique).

## Choisir le numéro

- **Correctif** (`0.1.1`) : corrections seules, rien de nouveau dans la ligne de commande ni dans le contrat.
- **Mineure** (`0.2.0`) : une commande, une option, un champ facultatif du contrat. Tant que la majeure vaut 0, une mineure peut aussi casser l'usage de la ligne de commande ; le CHANGELOG le dit alors en tête de section.
- **Majeure** (`1.0.0`, puis `2.0.0`) : un changement incompatible à partir de la 1.0.
- **Pré-version** (`0.2.0-rc.1`) : la GitHub Release est marquée pré-version et reprend les notes de la section `0.2.0`.

## Étapes

Exemple pour la 0.1.0.

1. Préparer le CHANGELOG dans une pull request vers `main`. Le contenu de `## [Unreleased]` devient la section de la version, datée du jour de la release, et une section `## [Unreleased]` vide reste au-dessus. Mettre à jour les liens en pied de fichier :

   ```markdown
   ## [Unreleased]

   ## [0.1.0] - 2026-12-10

   Contrat des connecteurs : 1.0.

   ### Ajouté

   - ...

   [Unreleased]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...HEAD
   [0.1.0]: https://github.com/MorganKryze/HDDataTracker/releases/tag/v0.1.0
   ```

   Les liens vers la documentation restent absolus (`https://github.com/MorganKryze/HDDataTracker/blob/main/...`) : une GitHub Release ne résout pas un lien relatif.

   Pour les versions suivantes, le lien de la version compare au tag précédent : `[0.2.0]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...v0.2.0`.

2. Une fois la pull request fusionnée, se placer sur `main` à jour et vérifier la version :

   ```sh
   git switch main && git pull --ff-only
   make release-check VERSION=0.1.0
   ```

   `release-check` refuse une autre branche que `main`, un arbre de travail modifié, un tag qui existe déjà, une version sans section dans le CHANGELOG. Il lance ensuite le portail de la CI (`lint`, `test`, `vuln`, `check-templates`), construit `dist/` et vérifie que le binaire de la machine affiche `hddatatracker 0.1.0`.

3. Poser le tag annoté et le pousser :

   ```sh
   git tag -a v0.1.0 -m "v0.1.0"
   git push origin v0.1.0
   ```

4. Suivre le workflow, puis vérifier ce qui a été publié :

   ```sh
   gh run watch "$(gh run list --workflow release --limit 1 --json databaseId --jq '.[0].databaseId')"
   gh release view v0.1.0
   gh release download v0.1.0 --dir /tmp/hddatatracker-v0.1.0
   cd /tmp/hddatatracker-v0.1.0 && shasum -a 256 -c SHA256SUMS
   gh attestation verify hddatatracker-linux-amd64 --repo MorganKryze/HDDataTracker
   ```

## Si le workflow échoue

- **Avant la publication** (job `build`) : rien n'est publié. Supprimer le tag, corriger sur `main` par une pull request, puis reprendre à l'étape 2 :

  ```sh
  git push --delete origin v0.1.0 && git tag -d v0.1.0
  ```

- **Pendant la publication** (job `publish`) : `gh release create` peut laisser un brouillon. Le supprimer (`gh release delete v0.1.0`) puis relancer le job depuis l'onglet Actions ; le tag ne bouge pas.
- **Une fois la release publiée** : ne jamais déplacer ni réutiliser le tag. Corriger sur `main` et publier un correctif, `0.1.1`.

## Ce que publie un tag

| Fichier | Contenu |
| --- | --- |
| `hddatatracker-darwin-amd64`, `hddatatracker-darwin-arm64` | macOS, Intel et Apple Silicon |
| `hddatatracker-linux-amd64`, `hddatatracker-linux-arm64` | Linux, binaire statique |
| `SHA256SUMS` | somme SHA-256 de chaque binaire |

Chaque fichier, `SHA256SUMS` compris, porte une attestation de provenance qui le relie au workflow et au commit qui l'ont produit. Windows n'est pas publié : le lanceur de connecteurs repose sur les groupes de processus Unix.

`make dist VERSION=X.Y.Z` reproduit les mêmes binaires en local, dans `dist/`.
