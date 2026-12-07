# Contribuer

Merci de passer par ici. HDDataTracker est un petit projet : une issue avant une grosse pull request évite du travail perdu.
Pour une nouvelle boutique, le connecteur vit dans son propre dépôt ; ce dépôt-ci ne reçoit que son entrée dans le hub (voir [Écrire un connecteur](docs/connectors.md)).

## Construire et tester

Il faut Go 1.27, `make` et `python3` 3.11 au moins.

```sh
make build            # bin/hddatatracker
make lint             # go vet et gofmt
make test             # tests Go, puis tests du modèle Python
make check-templates  # les deux modèles contre le contrat
make vuln             # govulncheck
```

La CI lance ces mêmes cibles sur chaque pull request. Les tests tournent sans réseau ni clé.

## Écrire le changement

- **Prose en français, noms en anglais.** Messages, commentaires, documentation et erreurs montrées à l'utilisateur en français ; fichiers, paquets, fonctions, clés JSON et options en anglais.
- **Typographie française** : espace fine insécable avant `:` `;` `?` `!`, guillemets « ». Jamais de tiret cadratin ni demi-cadratin.
- **Pas d'emoji**, ni dans le code, ni dans la documentation, ni dans les commits.
- **Les commentaires disent pourquoi**, pas ce que fait le code.
- **Un changement visible met à jour sa documentation** dans la même pull request. Un changement du contrat en change aussi la version et le document : une mineure n'ajoute que des champs facultatifs.

## Commits et pull requests

Commits au format Conventional Commits : type et portée en anglais, sujet en français, à la troisième personne, en minuscules, sans point final, 72 caractères au plus.

```text
fix(cli): refuse des critères null et les explique en français
docs(templates): dit que la vérification s'arrête à la première erreur
```

Une pull request reste petite et dit, en quelques lignes, ce qui change pour l'utilisateur et comment c'est prouvé.

## Signaler un problème

- Un bug : une [issue](https://github.com/MorganKryze/HDDataTracker/issues/new/choose), avec la commande lancée, la sortie obtenue et celle attendue.
- Une faille, ou un connecteur au comportement hostile : jamais en issue publique, voir [SECURITY.md](SECURITY.md).
