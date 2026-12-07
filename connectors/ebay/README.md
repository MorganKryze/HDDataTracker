# Connecteur eBay France

Ce connecteur cherche des annonces sur eBay France par l'API officielle Browse (`EBAY_FR`) et écrit les annonces au format du [contrat des connecteurs v1](../../docs/contract.md).
Il demande un jeton à eBay à chaque exécution, le garde en mémoire et ne l'écrit nulle part.
Prix et livraison sont en centimes ; une livraison qu'eBay ne chiffre pas reste inconnue (`null`), distincte d'une livraison gratuite.
Il n'écrit que des annonces que le contrat accepte et dit sur stderr pourquoi il écarte les autres.

## Créer la clé

1. Ouvrir un compte développeur sur [developer.ebay.com](https://developer.ebay.com).
2. Dans « Application Keys », créer le jeu de clés **Production**.
3. eBay demande alors de s'abonner aux notifications de suppression de compte, ou d'en être exempté. Choisir l'exemption : le connecteur n'émet aucun pseudo de vendeur, donc le cœur ne garde aucune donnée d'utilisateur eBay.
4. Mettre l'App ID dans `EBAY_CLIENT_ID` et le Cert ID dans `EBAY_CLIENT_SECRET`, dans l'environnement du shell :

```sh
export EBAY_CLIENT_ID=...
export EBAY_CLIENT_SECRET=...
```

Les deux valeurs ne vont jamais dans le dépôt. Le connecteur ne les écrit ni sur stderr, ni dans un message d'erreur : il nomme la variable qui manque, sans sa valeur.

## Construire

Depuis la racine du dépôt :

```sh
make build
```

Le connecteur est écrit dans `bin/ebay`, à côté de `bin/hddatatracker`. Les tests tournent sans réseau ni clé, sur des réponses d'exemple :

```sh
go test ./connectors/ebay
```

## Vérifier

```sh
./bin/hddatatracker connector check ./bin/ebay
```

La vérification appelle eBay pour de vrai : la clé doit être dans l'environnement. Sans elle, `search` sort avec le code 5 et la vérification échoue.

## Essayer sans clé

eBay met au moins un jour à activer un compte développeur. En attendant, un faux eBay local fait tourner le connecteur de bout en bout :

```sh
make ebay-demo
```

La cible construit le connecteur avec le tag `ebaydemo` dans `bin/ebay-demo`, puis lance `fakeebay` (`connectors/ebay/fakeebay`), qui écoute sur 127.0.0.1 seulement. `fakeebay` exécute `connector check` sur `bin/ebay-demo`, puis s'arrête. La vérification doit conclure « conforme ».

Le faux eBay accepte tout identifiant non vide. Il sert toujours les mêmes vingt annonces de disques NAS, quels que soient les critères : WD Red Plus, IronWolf Pro, Exos, Ultrastar et N300, dont deux SMR (WD60EFAX, WD40EFAX), deux sans frais de port connus et un lot de quatre. Pour lancer une recherche à la main :

```sh
echo '{"query":"NAS"}' | ./bin/fakeebay ./bin/ebay-demo search
```

Le build `ebaydemo` envoie toujours l'identifiant `demo` et le secret `demo`. Il ne lit jamais `EBAY_CLIENT_ID` ni `EBAY_CLIENT_SECRET` et ne les déclare pas : une vraie clé exportée dans le shell ne part pas vers le faux eBay. Seul ce build lit `EBAY_DEMO_BASE_URL`, et il n'accepte que `http://127.0.0.1:<port>` : toute autre adresse donne le code 2. `bin/ebay` ignore cette variable et n'appelle que l'API eBay. `go test ./connectors/ebay/fakeebay` refait ce parcours, en CI aussi.

Ce mode ne prouve rien sur la vraie API : seule l'épreuve réelle `make test-real` le fait.

## Critères

| Critère | Effet |
| --- | --- |
| `query` | mots-clés de la recherche ; obligatoire, eBay refuse une recherche sans mots-clés (code 2) |
| `conditions` | états eBay demandés, d'après la table ci-dessous ; sans ce critère, tous les états de la table |
| `max_price` | prix maximum, en euros seulement (une autre devise donne le code 2) |
| `ship_to` | pays de livraison, `FR` par défaut |
| `limit` | nombre d'annonces écrites, 200 par défaut, 1 000 au plus |

`capacity_gb_min`, `capacity_gb_max`, `form_factor`, `interface`, `class` et `brands` ne sont pas envoyés à eBay : le connecteur les ignore.

## États

| État eBay (`conditionId`) | État écrit |
| --- | --- |
| Neuf (1000) | `new` |
| Neuf autre (1500), Neuf avec défauts (1750) | `used` |
| Reconditionné (2000, 2010, 2020, 2030, 2500) | `refurbished` |
| Comme neuf (2750), Occasion (3000), Très bon état (4000), Bon état (5000), État acceptable (6000) | `used` |
| Pour pièces ou ne fonctionne pas (7000) | jamais demandé, jamais écrit |
| tout autre code | `unknown` |

« Neuf autre » et « Neuf avec défauts » comptent comme occasion : le disque a été déballé, parfois monté.

## Limites d'appels

Un compte eBay a droit à 5 000 appels par jour sur l'API Browse.

- Une recherche coûte un jeton, plus une page par tranche de 200 annonces (une page de plus au maximum, pour compenser les annonces écartées).
- Une lecture par id (`get`) coûte un jeton plus un appel.
- Un refus pour débit (429) donne le code 4, sans nouvelle tentative.

Une recherche s'arrête après 50 s, une lecture après 15 s.

## Codes de sortie

| Code | Sens |
| --- | --- |
| 0 | réussi |
| 1 | erreur : réseau, délai dépassé, réponse eBay inattendue, redirection |
| 2 | demande refusée : opération inconnue, JSON illisible, `query` vide, `max_price` hors euros |
| 3 | annonce introuvable (`get` seulement) |
| 4 | eBay limite les appels (429) |
| 5 | non configuré : `EBAY_CLIENT_ID` ou `EBAY_CLIENT_SECRET` absente, ou clé refusée par eBay |

## Variables transmises

Le cœur ne transmet au connecteur que les deux variables qu'il déclare, `EBAY_CLIENT_ID` et `EBAY_CLIENT_SECRET`, plus `PATH`, `HOME`, `TMPDIR`, `LANG` et `LC_ALL`. `HTTPS_PROXY` n'est pas transmise : derrière un proxy, le connecteur n'atteint pas eBay.

## Limites connues

- Les annonces à variantes (plusieurs capacités ou états sous une même annonce) sont écartées : leur prix est celui d'une seule variante, le prix au To serait faux.
- Aucune catégorie eBay n'est imposée : câbles, boîtiers et adaptateurs peuvent sortir parmi les annonces.
- Le connecteur ne vérifie pas qu'un autre connecteur déclare des variables au même préfixe : ce refus des préfixes chevauchants revient à l'installation, dans le cœur.

## Épreuve réelle

```sh
make test-real
```

L'épreuve se lance à la main, jamais en CI. Elle cherche « 12TB NAS » livrable en France (`testdata/real-criteria.json`, 50 annonces), vérifie chaque ligne avec le contrat, lit la première annonce par son id, puis lance `connector check` avec les mêmes critères. Sans clé, elle s'arrête avant tout appel avec le code 2 et ne montre que la longueur des deux variables.
