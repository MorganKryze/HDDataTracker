# Modèle de connecteur Python

Un connecteur d'exemple, écrit en Python, qui respecte le [contrat des connecteurs v1](../../docs/contract.md).
Il renvoie les trois mêmes annonces en dur que le modèle Go, sans réseau ni clé, et applique les critères `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` et `limit`.
Pour écrire le connecteur d'une boutique, copier ce dossier et remplacer les annonces d'exemple par l'appel à la boutique : les commentaires de `connector.py` marquent l'endroit.
Il tient en un fichier, sans dépendance.

## Prérequis

Python 3.11 au moins, bibliothèque standard seule : rien à installer. Le fichier est exécutable et commence par `#!/usr/bin/env python3`.

## Essayer à la main

Depuis ce dossier :

```sh
./connector.py describe
echo '{"query": "disque dur NAS", "capacity_gb_min": 12000, "limit": 5}' | ./connector.py search
echo '{"id": "exemple-2"}' | ./connector.py get
echo '{"id": "absent"}' | ./connector.py get; echo $?
```

La dernière commande n'écrit rien sur stdout et sort avec le code 3.

Les tests tournent sans réseau :

```sh
python3 -m unittest -v
```

## Vérifier

Depuis la racine du dépôt :

```sh
hddatatracker connector check ./connectors/template-python/connector.py
```

La vérification lance chaque opération du contrat et dit en français, étape par étape, ce qui respecte le contrat et ce qui ne le respecte pas. Elle lance le fichier lui-même : il doit rester exécutable (`chmod +x connector.py`, et `git update-index --chmod=+x connector.py` une fois suivi par git).

## Adapter

Changer `NAME`, `VERSION` et `SHOP` en tête de `connector.py`. Le nom suit le format du contrat : minuscules, chiffres et tirets, 40 caractères au plus, sans tiret en tête ni deux tirets de suite.
Remplacer ensuite `SAMPLES` par l'appel à la boutique dans `search` et `get`, et déclarer dans `CRITERIA` les seuls critères appliqués.

## Règles à garder

- Rien de secret sur stderr : ni clé, ni jeton, ni valeur d'une variable d'environnement. Nommer la variable suffit (« MA_BOUTIQUE_API_KEY absente »).
- Une clé se déclare dans `env` de `describe`, sous le préfixe du connecteur : son nom en majuscules, tirets changés en tirets bas, suivi d'un tiret bas (`ma-boutique` déclare `MA_BOUTIQUE_API_KEY`). Une variable sans ce préfixe fait refuser le connecteur. Le cœur transmet les variables déclarées à `search` et `get`, aucune à `describe`, qui doit répondre sans clé. `PATH`, `HOME`, `TMPDIR`, `LANG` et `LC_ALL` passent toujours et ne se déclarent pas.
- Les montants sont des entiers en centimes, jamais des flottants : `15900`, pas `159.0`. Une livraison inconnue s'écrit `null` (`None` en Python), distincte de `0` (gratuite).
- Une annonce par ligne : `json.dumps(..., ensure_ascii=False)` puis un saut de ligne. Le modèle force l'UTF-8 sur stdin et stdout, quelle que soit la locale reçue.
- Codes de sortie : 0 réussi, 1 erreur, 2 demande refusée, 3 annonce introuvable (`get` seulement), 4 limite de débit atteinte, 5 non configuré. Le code 3 ne sort que si la boutique dit que l'annonce n'existe plus ; une erreur réseau ou un délai dépassé sortent avec 1.
- Délais : 10 s pour `describe`, 60 s pour `search`, 20 s pour `get`. Au-delà, le cœur arrête le connecteur et tous les processus qu'il a lancés. Une recherche qui pagine s'arrête à `limit` annonces.

## Publier dans le hub

Une fois le connecteur dans son propre dépôt et déclaré conforme par `hddatatracker connector check`, ouvrir une pull request sur HDDataTracker qui ajoute son entrée à `hub/index.json`. La forme de l'entrée est dans la section « Publication dans le hub » du [contrat](../../docs/contract.md#publication-dans-le-hub).
