# Modèle de connecteur Go

Un connecteur d'exemple, écrit en Go, qui respecte le [contrat des connecteurs v1](../../docs/contract.md).
Il renvoie trois annonces en dur, sans réseau ni clé, et applique les critères `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` et `limit`.
Pour écrire le connecteur d'une boutique, copier ce dossier et remplacer les annonces d'exemple par l'appel à la boutique : les commentaires de `main.go` marquent l'endroit.
Ses tests valident ses sorties avec le paquet `contract` du cœur, celui qu'utilise `hddatatracker connector check`.

## Construire

Depuis la racine du dépôt :

```sh
go build -o template-go ./connectors/template-go
```

Les tests tournent sans réseau :

```sh
go test ./connectors/template-go
```

## Essayer à la main

```sh
./template-go describe
echo '{"query": "disque dur NAS", "capacity_gb_min": 12000, "limit": 5}' | ./template-go search
echo '{"id": "exemple-2"}' | ./template-go get
echo '{"id": "absent"}' | ./template-go get; echo $?
```

La dernière commande n'écrit rien sur stdout et sort avec le code 3.

## Vérifier

```sh
hddatatracker connector check ./template-go
```

La vérification lance chaque opération du contrat et dit en français, étape par étape, ce qui respecte le contrat et ce qui ne le respecte pas.

## Sortir le dossier du dépôt

Le modèle vit dans le module du cœur. Pour en faire un connecteur indépendant, copier le dossier ailleurs, puis :

```sh
go mod init github.com/exemple/ma-boutique-connector
go get github.com/MorganKryze/HDDataTracker/contract@latest
go build -o ma-boutique .
```

Changer ensuite `name`, `version` et `shop` en tête de `main.go`. Le nom suit le format du contrat : minuscules, chiffres et tirets, 40 caractères au plus, sans tiret en tête ni deux tirets de suite.

## Règles à garder

- Rien de secret sur stderr : ni clé, ni jeton, ni valeur d'une variable d'environnement. Nommer la variable suffit (« MA_BOUTIQUE_API_KEY absente »).
- Une clé se déclare dans `env` de `describe`, sous le préfixe du connecteur : son nom en majuscules, tirets changés en tirets bas, suivi d'un tiret bas (`ma-boutique` déclare `MA_BOUTIQUE_API_KEY`). Une variable sans ce préfixe fait refuser le connecteur. Le cœur transmet les variables déclarées à `search` et `get`, aucune à `describe`, qui doit répondre sans clé. `PATH`, `HOME`, `TMPDIR`, `LANG` et `LC_ALL` passent toujours et ne se déclarent pas.
- Les montants sont des entiers en centimes. Une livraison inconnue s'écrit `null`, distincte de `0` (gratuite).
- Codes de sortie : 0 réussi, 1 erreur, 2 demande refusée, 3 annonce introuvable (`get` seulement), 4 limite de débit atteinte, 5 non configuré. Le code 3 ne sort que si la boutique dit que l'annonce n'existe plus ; une erreur réseau ou un délai dépassé sortent avec 1.
- Délais : 10 s pour `describe`, 60 s pour `search`, 20 s pour `get`. Au-delà, le cœur arrête le connecteur et tous les processus qu'il a lancés. Une recherche qui pagine s'arrête à `limit` annonces.

## Publier dans le hub

Une fois le connecteur dans son propre dépôt et déclaré conforme par `hddatatracker connector check`, ouvrir une pull request sur HDDataTracker qui ajoute son entrée à `hub/index.json`. La forme de l'entrée est dans la section « Publication dans le hub » du [contrat](../../docs/contract.md#publication-dans-le-hub).
