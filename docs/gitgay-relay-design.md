# Relay xsh sur git.gay — design

Date : 2026-12-01
Statut : proposition, à approuver avant toute implémentation.

## 1. Intention

Le dépôt GitHub `benoitpetit/xsh` peut être fermé ou supprimé. À ce moment-là, le code source, les binaires de release et toutes les commandes d'installation disparaissent en même temps. Le site Cloudflare reste en ligne mais devient inutile : son URL courte `/install` redirige vers `raw.githubusercontent.com`, sa page d'accueil interroge l'API GitHub pour la version et affiche six liens de téléchargement GitHub.

L'objectif est un relay automatique, exact et sécurisé sur git.gay : GitHub reste le lieu de publication, git.gay devient le lieu de distribution pour l'utilisateur final. Le jour de la fermeture de GitHub, aucune intervention manuelle ne doit être nécessaire et aucune commande documentée ne doit casser.

## 2. État vérifié (inventaire)

Deux dépôts, tous deux sur GitHub, sans autre remote :

| Dépôt | Chemin | Branche | Remarque |
|---|---|---|---|
| CLI | `/home/ben/workspace/xsh` | `master` | 20 tags, dont un tag `latest` hérité pointant sur `0.0.1` — à mirrer tel quel |
| Site | `/home/ben/workspace/xsh_website` | `main` | 119 commits, aucun tag |

Points de rupture vérifiés, avec références :

- `scripts/install.sh:12,93,108,146,166` : version via `api.github.com`, octets via `github.com/.../releases/download/...`, replis `go install github.com/...` et `git clone https://github.com/...`. Aucun checksum.
- `scripts/install.ps1:11,40,52,64` : même dépendance, aucun checksum.
- `xsh_website/src/routes/install/+server.ts:4-6` : le `/install` court est une redirection 307 vers `raw.githubusercontent.com`. C'est le piège principal : Cloudflare reste up, la commande meurt quand même.
- `cmd/update.go:24,104` : URL API GitHub en dur et liste blanche exigeant `address.Host == "github.com"` et le chemin exact `/benoitpetit/xsh/releases/download/<tag>/<nom>`. Le SHA-256 est lu dans le champ `digest` de l'API GitHub (`update.go:37,107-113,182-191`).
- `go.mod:1` : `module github.com/benoitpetit/xsh` ; tous les imports internes utilisent ce chemin.
- `.github/workflows/release.yml:20-126` : 6 cibles, 12 archives, publication uniquement dans GitHub Releases via `softprops/action-gh-release@v2`. Aucun fichier de checksums généré.
- `xsh_website/src/lib/data/site.ts:2-3` : version affichée via `api.github.com/.../tags` ; `+page.svelte:222-252` : six liens de téléchargement GitHub ; `:1602` : `SKILL.md` via `raw.githubusercontent.com` ; `static/_headers:7` : CSP avec `api.github.com`.

Audit de sécurité du site terminé : **rien à masquer**. Aucun secret, token, clé, `.env`, `account_id`/`zone_id` dans les 65 fichiers trackés ni dans les 119 commits. Seules données personnelles : email auteur `bs.7416@proton.me` dans les métadonnées git (déjà public sur GitHub), ID Google Analytics historique `G-VT8WWZ16MW` dans des blobs supprimés (déjà public, simple identifiant de mesure), handles de dons et posts X publics. Le miroir doit absolument être **git-based**, jamais `cp -r` : le dossier local contient `node_modules/` (294 Mo), `.svelte-kit/`, `.superpowers/` et `.skillgraph/skillgraph.db` avec des chemins `/home/ben/...` non trackés.

Compte git.gay vérifié : `https://git.gay/starbyte`, vide, créé le 2026-12-01. git.gay est un fork de Forgejo 18 : dépôts, CI, releases avec fichiers joints, pages.gay. Conditions : « you are responsible for making your own backups » et limite implicite de quelques Go. `git.gay/starbyte/xsh?go-get=1` répond bien avec une balise `go-import` valide.

## 3. Objectifs

1. Miroir Git exact et automatique des deux dépôts vers `starbyte/xsh` et `starbyte/xsh_website`.
2. Miroir automatique des releases : 12 archives + manifeste de checksums, sur git.gay.
3. Toutes les commandes et tous les liens exposés aux utilisateurs pointent vers git.gay ou vers le site Cloudflare qui pointe lui-même vers git.gay.
4. `xsh update` découvre et vérifie les binaires via git.gay, sans GitHub.
5. Relais statique du site sur pages.gay, synchronisé automatiquement.
6. Aucune action manuelle le jour où GitHub ferme.
7. Vérification d'intégrité des binaires à chaque installation et mise à jour.

## 4. Non-objectifs et anti-objectifs

Non-objectifs :

- Mirrer les issues, PR et commentaires (inutile pour installer ; peut être ajouté plus tard).
- Remplacer le site Cloudflare : il reste le site principal.
- Écrire dans git.gay : GitHub reste la source de vérité, git.gay est un miroir en lecture seule pour les utilisateurs.
- Réécrire l'historique git pour masquer un email déjà public : sans bénéfice.

Anti-objectifs (ce qui ferait échouer le projet même s'il « marche ») :

- Exposer des fichiers locaux non trackés via une copie de dossier au lieu d'un clone git.
- Laisser une commande documentée qui dépend silencieusement de GitHub.
- Stocker un token git.gay dans un fichier du dépôt.
- Figer un mauvais `go.mod` dans le checksum database de Go (caching définitif).

## 5. Architecture

### 5.1 Miroir Git

Créer les deux dépôts sur git.gay sous `starbyte` avec les mêmes noms. Pour chacun, utiliser « New Migration » avec « This repository will be a mirror », URL source GitHub, case « mirror » cochée, sans filtre de branche (donc `git push --mirror` sémantique : toutes branches, tous tags, y compris le tag `latest` hérité). Forgejo ne permet de configurer un miroir entrant qu'à la création.

En complément, un workflow GitHub Actions déclenche une synchronisation immédiate après chaque push et chaque tag via `POST /api/v1/repos/starbyte/<repo>/mirror-sync` avec un token git.gay stocké dans les Secrets GitHub. La synchronisation périodique native reste filet de sécurité. Le jour où GitHub ferme, le miroir est donc à jour au plus près de la dernière modification.

### 5.2 Releases et binaires

Le pipeline de release existant (`release.yml`) garde sa matrice de 6 cibles et sa publication GitHub. Ajouter après publication :

1. Générer `checksums.txt` (une ligne `<sha256>  <nom de fichier>` par archive, les 12 archives).
2. Déposer ce fichier dans la Release GitHub pour compatibilité ascendante.
3. Publier les 12 archives + `checksums.txt` dans la Release git.gay du même tag via l'API Forgejo (`POST /api/v1/repos/starbyte/xsh/releases`, puis `.../releases/{id}/assets?name=...`), avec le corps de notes de release.
4. Rendre l'opération idempotente : si la release existe, ne pas la recréer, remplacer les assets par nom.

Backfill : toutes les releases historiques de GitHub sont recopiées, pas seulement la dernière, afin que les versions épinglées restent téléchargeables. Le tag `latest` hérité est recopié comme donnée historique (miroir exact), mais il ne doit jamais être utilisé pour résoudre « dernière version » : la résolution se fait via la liste des tags filtrée par l'expression semver déjà présente dans `cmd/update.go:28`. Pour chaque release historique sans manifeste, `checksums.txt` est calculé depuis les assets déjà publiés.

Fournir la même logique dans un script `scripts/mirror-release.sh` appelable à la main. Son rôle est le backfill et la resynchronisation **tant que GitHub est en ligne** ; une fois GitHub fermé, les releases git.gay deviennent l'artefact de référence et il n'y a pas de reconstruction (rebuild from source produirait des octets et des checksums différents). Ce script n'a donc pas besoin de source de binaires alternative.

### 5.3 Module Go et `go install`

Passer `go.mod:1` à `module git.gay/starbyte/xsh` et réécrire mécaniquement tous les imports internes. Vérifier `go vet ./...` avant de taguer : le checksum database de Go met en cache définitivement la première configuration vue pour une version, donc le `go.mod` doit être définitif avant le premier tag sur ce chemin.

Publier un tag neuf (par exemple `v0.2.1`) contenant à la fois ce changement de module et les corrections de `cmd/update.go`. Documenter `go install git.gay/starbyte/xsh@latest`. L'ancien chemin GitHub continue de fonctionner tant que GitHub est en ligne, sans être garanti ensuite.

Ce choix évite une dépendance au site Cloudflare pour la résolution Go. Un chemin vanity `xsh.devbyben.fr/xsh` aurait été plus lisible mais ajoute une couche qui peut tomber.

### 5.4 Mise à jour binaire

Réécrire `cmd/update.go` :

- Résolution de la version : `GET https://git.gay/api/v1/repos/starbyte/xsh/tags`, filtrage par l'expression semver existante (`cmd/update.go:28`), puis récupération de la release par tag. Ne pas utiliser `/releases/latest`, qui pourrait renvoyer le tag `latest` hérité.
- Source primaire des octets et du manifeste : git.gay.
- Source de repli : API GitHub, uniquement si la requête git.gay échoue (réseau indisponible, release pas encore synchronisée). Une fois GitHub fermé, ce repli échoue normalement et la source primaire suffit.
- Liste blanche : accepter `git.gay` avec le chemin `/starbyte/xsh/releases/download/<tag>/<nom>`, et garder l'ancien chemin GitHub pour compatibilité.
- Limite connue : un binaire déjà installé contient l'ancien code et continue d'appeler GitHub jusqu'à ce qu'il soit remplacé. Ça ne peut pas être corrigé rétroactivement ; c'est le script d'installation et la documentation qui assurent la migration.
- Intégrité : lire `checksums.txt` dans la release sélectionnée et vérifier le SHA-256 du binaire téléchargé, quelle que soit la source. Conserver le champ `digest` GitHub comme vérification supplémentaire quand disponible.
- Conserver la limite de taille, les redirections HTTPS uniquement et la logique de remplacement par étapes.

Mettre à jour `cmd/update_test.go` (le test `:59` code en dur l'URL GitHub) pour couvrir les deux sources et le manifeste.

### 5.5 Scripts d'installation et URL courte

`scripts/install.sh` et `scripts/install.ps1` :

- Interroger d'abord git.gay pour la dernière version, puis GitHub en repli.
- Télécharger le binaire depuis git.gay, avec GitHub en repli.
- Télécharger `checksums.txt` et vérifier le SHA-256 avant installation ; échouer bruyamment si le checksum manque ou ne correspond pas.
- Replis : `go install git.gay/starbyte/xsh@latest` et `git clone https://git.gay/starbyte/xsh.git`.

`xsh_website/src/routes/install/+server.ts` : arrêter la redirection vers `raw.githubusercontent.com`. Le endpoint doit servir les scripts depuis le site lui-même (fichiers statiques dans `static/install/`), ou renvoyer leur contenu directement. Le site ne dépend plus de GitHub raw, et le script servi est le même fichier que celui du miroir git.gay.

### 5.6 Site Cloudflare

Remplacer dans le dépôt `xsh_website` :

- `src/lib/data/site.ts:2-3` : API des releases/tags git.gay au lieu de GitHub.
- `src/routes/+page.svelte` : six liens de download, liens dépôt/issues/releases/star, lien `SKILL.md`, sections JSON-LD : URLs git.gay.
- `static/_headers:7` : CSP autorisant `git.gay` et son API ; retirer `api.github.com` devenu inutile.
- `src/routes/privacy/+page.svelte` : remplacer l'explication de la requête GitHub par git.gay.
- `src/app.html` : retirer le `preconnect` vers `api.github.com`.
- `README.md` et scripts de tests qui font référence aux anciennes URLs.

Conserver `xsh.devbyben.fr` comme URL canonique.

### 5.7 Relais pages.gay

Ajouter une branche `pages` au dépôt `benoitpetit/xsh_website`, générée automatiquement par CI, contenant le même source SvelteKit compilé avec un second `svelte.config.js` utilisant `adapter-static` et le prerender activé pour toutes les routes (les trois endpoints serveur sont figés au build : `/install` devient un fichier statique, `sitemap.xml` et la version sont générés à la compilation). Le détail de la configuration relève du builder ; l'exigence est que le contenu visible soit identique au site Cloudflare à la date du build.

- mêmes commandes d'installation, mêmes liens de téléchargement git.gay ;
- un fichier statique `install` (script shell brut) et `install.ps1` à la racine, pour que `curl -fsSL https://starbyte.pages.gay/xsh_website/install | bash` fonctionne sans Cloudflare ;
- pas de endpoint serveur : pages.gay est statique, donc la version affichée y est figée au moment du build (acceptable pour un relais).

Le miroir Forgejo `starbyte/xsh_website` réplique cette branche comme les autres ; l'URL du relais est `https://starbyte.pages.gay/xsh_website`. Créer la branche `pages` dans le dépôt GitHub source évite qu'un `git push --mirror` du miroir l'écrase.

### 5.8 Sécurité

- `checksums.txt` généré à chaque release, publié sur GitHub **et** git.gay.
- Vérification SHA-256 obligatoire dans `install.sh`, `install.ps1` et `xsh update`.
- Pas de signature GPG : tu n'as pas de clé dédiée, donc on s'en tient au SHA-256 sur HTTPS. Aucune `.asc` à publier, aucun vérificateur de signature à écrire.
- Token d'API git.gay uniquement dans les Secrets GitHub, jamais dans un fichier tracké.
- **Tous** les commits et push vers git.gay doivent utiliser exclusivement `~/.ssh/id_ed25519_neutre` (`developer001@free`, empreinte `VS/vtOI…qy21oG2tdE`) — jamais `~/.ssh/id_ed25519`, qui est la clé du compte GitHub. Concrètement : déposer la clé publique neutre sur le compte git.gay (ou comme deploy key des dépôts), puis forcer son usage via un bloc `Host git.gay` avec `IdentityFile ~/.ssh/id_ed25519_neutre` et `IdentitiesOnly yes`, ou via `GIT_SSH_COMMAND` explicite. La clé reste hors des dépôts, donc hors du miroir. Elle n'est actuellement enregistrée nulle part (GitHub ne connaît que `id_ed25519`, et `git.gay/starbyte.keys` est vide).
- Miroir exclusivement git-based, pour ne pas publier les fichiers locaux ignorés.

### 5.9 Risque résiduel

git.gay indique explicitement que l'utilisateur est responsable de ses sauvegardes. Le relay protège contre la fermeture de GitHub, pas contre la fermeture du compte git.gay ni d'un incident chez besties. Une troisième copie (clone bare local et/ou archive des releases sur un stockage dont tu es propriétaire) est recommandée mais hors périmètre de ce design tant que tu ne la demandes pas.

## 6. Décisions prises ici

| Sujet | Décision | Raison |
|---|---|---|
| Source de vérité | GitHub, publication inchangée | Correspond à ton workflow actuel et à ta confirmation |
| Distribution | git.gay pour code, binaires, checksums et site | Aucune commande exposée ne dépend de GitHub le jour J |
| Synchronisation | Miroir entrant Forgejo + déclenchement API depuis GitHub Actions | Exactitude Git native, immédiateté, un seul chemin d'écriture |
| Module Go | `git.gay/starbyte/xsh` | `go-import` vérifié ; indépendant du site Cloudflare |
| Relais site | Branche `pages` du dépôt `xsh_website` → `starbyte.pages.gay/xsh_website` | Une seule source, survivrait au site principal |
| Intégrité | SHA-256 sur HTTPS, sans signature GPG | Tu n'as pas de clé GPG dédiée |
| Accès git.gay | Token API dans GitHub Secrets ; **tous** les push SSH avec `id_ed25519_neutre`, jamais la clé GitHub | Automatisation sans exposer la clé personnelle liée à ton email |
| Backfill | Toutes les releases historiques, avec checksums calculés | « Miroir exact, vraiment tout » ; versions épinglées conservées |
| Résolution version | Liste des tags filtrée par semver, pas `/releases/latest` | Le tag `latest` hérité pointe sur `0.0.1` |
| Miroir de release | Backfill/sync tant que GitHub existe, pas de rebuild après | Les releases git.gay deviennent l'artefact de référence |
| Build pages.gay | Même source SvelteKit, second config `adapter-static`, prerender | Relais visuellement identique, figé au build |
| Sauvegarde | Hors périmètre, risque documenté | Tu as demandé git.gay comme service de relay |

## 7. Laissé au builder

- Créer les dépôts et configurer les miroirs sur git.gay via le navigateur (session connectée).
- Créer le token git.gay et le déposer dans les Secrets GitHub.
- Écrire les workflows, le script de miroir de release, les changements Go, les scripts d'installation et les changements du site.
- Générer la branche `pages`.
- Exécuter la checklist de vérification ci-dessous.

## 8. Vérification attendue

1. `git ls-remote` GitHub vs git.gay : mêmes refs, mêmes SHA pour les deux dépôts.
2. API Forgejo : liste des assets de la dernière release identique à GitHub (noms, tailles, SHA-256).
3. `go install git.gay/starbyte/xsh@<tag>` dans un cache Go vide, avec le `GOPROXY` public par défaut. Si `proxy.golang.org` ne parvient pas à résoudre git.gay, documenter `GOPROXY=direct` (ou `GONOPROXY=git.gay`) comme solution de repli et l'indiquer dans README/SKILL. Le `LICENSE` MIT à la racine doit rester présent pour que le proxy mette le module en cache durablement.
4. Installation via `curl -fsSL https://xsh.devbyben.fr/install | bash` avec `github.com` bloqué (DNS/hôtes) : succès.
5. Installation PowerShell équivalente avec `github.com` bloqué : succès.
6. `xsh update --check` et `xsh update` avec `github.com` bloqué : succès, checksum vérifié.
7. `https://starbyte.pages.gay/xsh_website` s'affiche et `curl .../xsh/install | bash` fonctionne.
8. Contrôle négatif : un binaire modifié doit être refusé par le checksum.
