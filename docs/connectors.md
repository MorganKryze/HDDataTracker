# Écrire un connecteur

Un connecteur ajoute une boutique à HDDataTracker sans toucher au cœur.
Cette page suit le chemin d'un auteur : partir d'un modèle, le brancher sur la boutique, le vérifier, le publier dans le hub.
Les règles exactes sont dans le [contrat](contract.md) ; en cas de doute, c'est lui qui tranche.

## Choisir un modèle

| Modèle | Prérequis | Point de départ |
| --- | --- | --- |
| [Go](../connectors/template-go/README.md) | Go 1.27 | `main.go`, un binaire à construire ; ses tests valident les sorties avec le paquet `contract` du cœur |
| [Python](../connectors/template-python/README.md) | Python 3.11 au moins, bibliothèque standard seule | `connector.py`, un fichier exécutable sans dépendance |

Les deux renvoient les trois mêmes annonces d'exemple, sans réseau ni clé, et appliquent les critères `query`, `capacity_gb_min`, `capacity_gb_max`, `conditions`, `max_price` et `limit`.
Un autre langage convient aussi : le cœur ne lance qu'un exécutable qui lit stdin et écrit stdout.

## Brancher la boutique

1. Copier le dossier du modèle dans un nouveau dépôt.
2. Changer le nom, la version et la boutique en tête du fichier. Le nom tient en minuscules, chiffres et tirets, 40 caractères au plus.
3. Remplacer les annonces d'exemple par l'appel à la boutique dans `search` et `get` : les commentaires du modèle marquent l'endroit.
4. Déclarer dans `criteria` les seuls critères appliqués, et dans `env` les clés nécessaires, sous le préfixe du connecteur (`ma-boutique` déclare `MA_BOUTIQUE_API_KEY`).

Les règles qui font le plus souvent refuser un connecteur :

- un montant décimal au lieu d'un entier en centimes (`18990`, pas `189.90`) ;
- une livraison inconnue écrite `0` au lieu de `null` : `0` veut dire gratuite ;
- un code 3 rendu sur une erreur réseau : seul un `get` dont la boutique dit que l'annonce n'existe plus sort avec 3 ;
- une clé, un jeton ou la valeur d'une variable écrits sur stderr ;
- un `describe` qui exige une clé : il doit répondre sans aucune variable.

## Vérifier

```sh
hddatatracker connector check <chemin>
```

La vérification lance `describe`, `search`, `get`, puis `get` d'un id inconnu, et s'arrête à la première étape ratée en donnant la raison.
Par défaut, elle cherche 5 annonces « disque dur NAS » livrables en France ; `--criteria <fichier>` fournit d'autres critères, utiles quand la boutique demande une requête précise.
Un connecteur qui a besoin d'une clé la lit dans l'environnement : la vérification nomme chaque variable déclarée et dit si elle est posée, sans jamais en afficher la valeur.

## Publier dans le hub

Le hub, [`hub/index.json`](../hub/index.json), liste les connecteurs connus. Le cœur n'y télécharge ni n'exécute rien : c'est une donnée.

1. Publier le connecteur dans son propre dépôt, avec un README qui dit comment le construire et quelles variables il attend.
2. Obtenir le verdict « conforme au contrat 1.0 ».
3. Ouvrir une pull request sur HDDataTracker qui ajoute une seule entrée à `hub/index.json`, sous la forme décrite dans le [contrat](contract.md#publication-dans-le-hub).

`go test ./internal/hub` relit l'index : une clé inconnue, un nom en double ou une adresse qui n'est pas en https font échouer le test, et donc la CI de la pull request.
