# Sécurité

HDDataTracker lance des programmes tiers, les connecteurs, et traite leur sortie comme une entrée non fiable.
Une faille dans le cœur, ou un connecteur qui se comporte en hostile, se signale en privé, jamais dans une issue publique.

## Signaler

Par le signalement privé de GitHub : onglet **Security** du dépôt, puis **Report a vulnerability** ([lien direct](https://github.com/MorganKryze/HDDataTracker/security/advisories/new)).

Le signalement dit, autant que possible :

- la version ou le commit concerné (`hddatatracker version`) ;
- ce qui se passe et ce qui devrait se passer ;
- de quoi le reproduire : un connecteur minimal, une ligne d'annonce, des critères.

La réponse arrive dans l'avis privé ouvert par le signalement. Le correctif et l'avis public y sont préparés ensemble, avec le crédit de la personne qui a signalé si elle le souhaite.

## Ce qui compte comme une faille

- Une annonce qui passe la validation alors que le [contrat](docs/contract.md) la refuse : caractère invisible, adresse non https, montant hors bornes.
- Un connecteur qui dépasse une borne sans être arrêté : délai, taille de sortie, processus qui survivent à l'arrêt.
- Une variable d'environnement transmise à un connecteur qui ne l'a pas déclarée, ou la valeur d'une clé écrite quelque part.
- Un connecteur listé dans [`hub/index.json`](hub/index.json) qui collecte des données, exécute autre chose que sa recherche ou ment sur ce qu'il fait. Son entrée est retirée du hub dès le signalement confirmé.

## Ce qui n'en est pas une

L'isolation des secrets s'arrête à l'utilisateur courant : un processus lancé par le même utilisateur peut lire l'environnement de son parent. Le contrat le dit, dans « Environnement transmis » : l'environnement minimal évite qu'un connecteur maladroit reçoive une clé qui ne lui est pas destinée, il n'arrête pas un connecteur hostile. N'installer que des connecteurs dont on a lu le code.

## Versions suivies

Seule la branche `main` reçoit des correctifs de sécurité tant qu'aucune version n'est publiée.
