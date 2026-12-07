# Contrat des connecteurs, version 1.0

Un connecteur est un programme indépendant, écrit dans n'importe quel langage, que HDDataTracker lance pour chercher des annonces de disques durs dans une boutique.
Ce document dit ce que le connecteur reçoit, ce qu'il renvoie et ce que le cœur accepte.
Le cœur traite tout ce qu'un connecteur écrit comme une entrée non fiable : délai, sortie bornée, environnement minimal, chaque annonce validée.
Version du contrat : `1.0`. Un connecteur 1.x est accepté par tout cœur 1.x.

## Opérations

Le connecteur reçoit l'opération en premier argument. Il lit son entrée sur stdin, écrit sa réponse sur stdout et réserve stderr à un texte libre pour l'humain.

| Opération | Appel | Entrée (stdin) | Sortie (stdout) | Délai |
| --- | --- | --- | --- | --- |
| se présenter | `<connecteur> describe` | rien | un objet JSON : `contract` (`"1.0"`), `name`, `version`, `shop`, `criteria` (clés comprises), `env` (variables requises), `limits` (débit par jour, résultats max) | 10 s |
| chercher | `<connecteur> search` | un objet JSON de critères | une annonce JSON par ligne, zéro ligne si rien | 60 s |
| lire par id | `<connecteur> get` | `{"id": "..."}` | exactement une annonce, ou rien avec le code 3 si elle a disparu | 20 s |

Toutes les opérations sont obligatoires. `get` sert au suivi du prix d'une annonce déjà vue.

### Réponse de `describe`

```json
{
  "contract": "1.0",
  "name": "ma-boutique",
  "version": "0.1.0",
  "shop": "Ma boutique",
  "criteria": ["query", "capacity_gb_min", "limit"],
  "env": [{"name": "MA_BOUTIQUE_API_KEY", "required": true}],
  "limits": {"requests_per_day": 5000, "max_results": 1000}
}
```

- `contract` : version du contrat parlée, de la forme `1.x`. Une autre majeure ou une version illisible fait refuser le connecteur.
- `name` : minuscules, chiffres et tirets, 40 caractères au plus, sans tiret en tête ni deux tirets de suite.
- `version`, `shop` : texte non vide, qui ne soit pas fait seulement d'espaces.
- `criteria` : les clés de critères que le connecteur applique, parmi celles de la section suivante.
- `env` : les variables d'environnement dont le connecteur a besoin. Noms en `A-Z`, `0-9` et `_`, une lettre en tête. Chaque nom commence par le préfixe du connecteur, son nom en majuscules où les tirets deviennent des tirets bas, suivi d'un tiret bas : `ebay` déclare `EBAY_CLIENT_ID`, `ma-boutique` déclare `MA_BOUTIQUE_API_KEY`. Une variable sans ce préfixe fait refuser le connecteur. `PATH`, `HOME`, `TMPDIR`, `LANG` et `LC_ALL` ne se déclarent pas : elles sont toujours transmises.
- `limits` : entiers positifs ou nuls, facultatifs.

`describe` tourne sans aucune variable déclarée : un connecteur doit pouvoir se présenter sans clé.

## Critères

La recherche reçoit un objet JSON sur stdin. Tous les critères sont facultatifs. Un connecteur ignore les clés qu'il ne comprend pas et déclare dans `describe` celles qu'il applique.

| Clé | Valeur |
| --- | --- |
| `query` | texte libre, 200 caractères au plus |
| `capacity_gb_min`, `capacity_gb_max` | entiers en Go, le minimum ne dépasse pas le maximum |
| `form_factor` | `3.5` ou `2.5` |
| `interface` | `sata` ou `sas` |
| `class` | `nas`, `enterprise` ou `desktop` |
| `brands` | liste de marques |
| `conditions` | liste parmi `new`, `refurbished`, `used` |
| `max_price` | `{"amount": <centimes>, "currency": "EUR"}` |
| `ship_to` | code pays ISO 3166 en deux majuscules ; le cœur envoie `FR` par défaut |
| `limit` | nombre d'annonces voulues, de 1 à 1 000 ; le connecteur pagine lui-même |

Le cœur refuse des critères invalides avant de lancer le connecteur.

Exemple : `{"query": "disque dur NAS", "capacity_gb_min": 12000, "ship_to": "FR", "limit": 50}`

## Annonce

Une annonce est un objet JSON sur une seule ligne. Les champs inconnus sont ignorés.

| Champ | Obligatoire | Règle |
| --- | --- | --- |
| `id` | oui | identifiant de la boutique, 256 octets au plus (le caractère `\|` est admis) |
| `title` | oui | 500 caractères au plus |
| `url` | oui | adresse https absolue, 2 048 octets au plus. Hôte en lettres ASCII, chiffres, tirets et points (un nom international s'écrit en punycode `xn--`), aucun identifiant avant l'hôte, port de 1 à 65 535 |
| `price` | oui | `{"amount": <centimes, entier > 0>, "currency": "EUR"}` |
| `shipping` | non | même forme, `0` = gratuite, `null` ou absent = inconnue vers le pays demandé |
| `condition` | oui | `new`, `refurbished`, `used`, `unknown` |
| `condition_text`, `brand`, `model` | non | texte libre de la boutique, 500 caractères au plus |
| `seller` | non | `name`, `feedback_percent` (0 à 100), `feedback_count` |
| `availability` | non | `in_stock`, `limited`, `out_of_stock`, `unknown` |
| `buying_format` | non | `fixed_price`, `auction` |
| `capacity_gb`, `form_factor`, `interface`, `item_country`, `ends_at` | non | indices structurés ; le cœur les recalcule depuis le titre s'ils manquent |

Précisions :

- `id`, `title` et `seller.name`, quand le vendeur est donné, ne sont ni vides ni faits seulement d'espaces.
- Les montants sont des entiers en centimes, jamais des nombres décimaux : `189.90` s'écrit `18990`. Un montant va de 1 (0 pour `shipping`) à 1 000 000 000 centimes. La devise est un code ISO 4217 en trois majuscules.
- `capacity_gb` est un entier en Go, `form_factor` et `interface` prennent les valeurs des critères, `item_country` est un code pays ISO 3166 en deux majuscules, `ends_at` une date RFC 3339 (`2026-12-31T10:00:00Z`).

Exemple :

```json
{"id":"a-1","title":"Seagate IronWolf 8 To","url":"https://boutique.example/a-1","price":{"amount":15900,"currency":"EUR"},"shipping":null,"condition":"used","capacity_gb":8000}
```

Une ligne qui n'est pas une annonce valide est écartée, avec son numéro et sa raison, et les autres annonces sont gardées : JSON cassé, UTF-8 invalide, champ obligatoire manquant, type faux, borne dépassée, adresse non https, montant non entier ou hors bornes, valeur hors liste, id déjà reçu.

## Règle de texte

Les champs texte suivent une liste blanche : seuls les caractères visibles (lettres, marques, chiffres, ponctuation, symboles) et les espaces de la catégorie Unicode Zs passent. Les espaces insécables sont donc admises.

Une ligne est écartée si un de ses textes contient :

- un caractère de contrôle (Cc), tabulation et saut de ligne compris ;
- un format invisible (Cf) : contrôle de direction, largeur nulle, trait d'union conditionnel ;
- un séparateur de ligne (Zl) ou de paragraphe (Zp) ;
- un caractère d'usage privé (Co), un substitut (Cs) ou un non-caractère ;
- un caractère graphique mais invisible : remplissage hangul (U+3164), point ignorable par défaut (U+034F), sélecteur de variante (U+FE00 à U+FE0F, U+E0100 à U+E01EF).

Seule exception : le sélecteur emoji U+FE0F passe, une fois, juste après un caractère visible qui n'est ni une espace, ni une marque, ni un sélecteur. Il garde l'emoji d'un titre. Une suite de sélecteurs, qui cacherait des données sous un titre d'apparence anodine, reste refusée.

Une liste noire laisserait passer un jour un caractère invisible qui trompe l'affichage. Le prix de cette règle : un titre qui contient un caractère exotique légitime est écarté entier.

## Codes de sortie

| Code | Sens |
| --- | --- |
| 0 | réussi |
| 1 | erreur |
| 2 | demande refusée (entrée invalide) |
| 3 | annonce introuvable (`get` seulement) |
| 4 | limite de débit atteinte |
| 5 | non configuré, par exemple une clé absente |

Seul le code 3 de `get` dit qu'une annonce a disparu. Un délai dépassé, une erreur ou une sortie vide ne disent rien de l'annonce : elle reste suivie. Un code non nul n'est jamais lu comme un résultat complet.

Stderr est un texte libre pour l'humain. Il ne contient jamais de clé.

## Bornes par défaut

| Borne | Valeur | Ce que fait le cœur |
| --- | --- | --- |
| délai | 10 s `describe`, 60 s `search`, 20 s `get` | arrête le connecteur et tous les processus qu'il a lancés, signale un dépassement de délai, jamais un résultat vide |
| ligne | 64 Kio | écarte la ligne et continue |
| sortie | 8 Mio | arrête le connecteur, garde les annonces valides déjà lues, marque le résultat tronqué |
| annonces | 1 000 par recherche | même chose |
| stderr | 8 Kio | en garde 8 Kio au plus, vide le reste sans bloquer le connecteur |

Le cœur peut régler ces bornes par appel sans changer le contrat.

## Environnement transmis

Le cœur lance le connecteur sans shell, avec un environnement minimal :

- toujours `PATH`, `HOME`, `TMPDIR`, `LANG` et `LC_ALL` ;
- pour `search` et `get`, en plus, les variables déclarées dans `env` par `describe` ;
- pour `describe`, aucune variable déclarée.

Aucune autre variable ne passe. Le cœur n'écrit jamais la valeur d'une variable, seulement son nom. L'installation d'un connecteur affiche les variables qu'il déclare.

L'isolation des secrets s'arrête à l'utilisateur courant : un processus lancé par le même utilisateur peut lire l'environnement de son parent (`ps -E` sous macOS, `/proc/<pid>/environ` sous Linux). L'environnement minimal évite qu'un connecteur maladroit reçoive une clé qui ne lui est pas destinée, et rend visible ce que chacun reçoit. Il n'arrête pas un connecteur hostile.

## Règles de version

- Une version mineure (`1.1`, `1.2`) n'ajoute que des champs facultatifs. Un connecteur 1.1 reste lisible par un cœur 1.0, qui ignore ce qu'il ne connaît pas.
- Une version majeure (`2.0`) est un changement incompatible : elle a son propre document, et le cœur refuse un connecteur dont la majeure n'est pas la sienne en nommant les deux versions.
- La version du contrat est indépendante de celle de HDDataTracker. `hddatatracker version` affiche les deux, et chaque version de HDDataTracker dit dans le [CHANGELOG](../CHANGELOG.md) le contrat qu'elle parle. [releasing.md](releasing.md#deux-numéros) dit comment les deux numéros bougent ensemble.

## Publication dans le hub

Le hub est la liste des connecteurs connus, dans `hub/index.json`. C'est une donnée : le cœur ne télécharge ni n'exécute rien depuis le hub.

Pour publier un connecteur, ouvrir une pull request qui ajoute une entrée, une seule par pull request :

```json
{
  "name": "ma-boutique",
  "repo": "https://github.com/exemple/ma-boutique-connector",
  "contract": "1.0",
  "shop": "Ma boutique",
  "description": "Annonces de disques durs de Ma boutique"
}
```

`name` suit le format de `describe` et reste unique dans l'index, `repo` est une adresse https, `contract` une version lisible, `shop` un texte non vide. Avant d'ouvrir la pull request, `hddatatracker connector check <chemin>` doit déclarer le connecteur conforme.

## Historique

| Version | Date | Changement |
| --- | --- | --- |
| 1.0 | 2026-12-07 | première version |
