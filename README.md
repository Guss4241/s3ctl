# s3ctl

Plan de contrôle **GitOps** pour les *bucket policies* (JSON) et la configuration **CORS** de buckets
S3-compatibles (OVH Object Storage, MinIO, AWS S3). Binaire Go unique servant une SPA Vue 3.

L'UI OVHcloud est incomplète pour la gestion fine des droits : `s3ctl` permet de
1. **éditer/injecter** un JSON de policy ou de CORS et l'appliquer à un bucket live **après diff + confirmation** ;
2. **synchroniser** l'état désiré depuis un dépôt git déclaratif et **y réécrire** (commit + PR) ;
3. afficher le **drift** entre l'état git (désiré) et le live (API S3).

Outil **générique / multi-compte**. Aucun secret n'est stocké : clés S3 et token git sont injectés
par l'environnement (K8s Secrets / Vault en amont).

## Statut

En cours de développement (MVP). Voir le plan :
`~/.claude/plans/j-aimerai-creer-une-application-binary-wombat.md`.

## Architecture

Binaire Go unique. SPA Vue (embarquée via `go:embed`) ↔ API HTTP/JSON (cookie de session) ↔ services
internes. Deux systèmes externes : l'endpoint S3 et le remote git. Pas de base de données (audit en
JSONL append-only).

```
cmd/s3ctl            point d'entrée
internal/config      chargement config YAML + overlay env, résolution des secrets
internal/s3svc       client S3 multi-compte (endpoint + path-style), Get/Put/Delete Policy & CORS
internal/gitsvc      clone/pull/commit/PR + convention de layout du repo
internal/model       types canoniques (policy, cors, drift)
internal/normalize   canonicalisation JSON (cœur de correction) — testé par golden files
internal/driftengine normalize(live) vs normalize(desired) -> DriftResult + diff unifié
internal/auth        Authenticator (local MVP ; OIDC en stub)
internal/audit       journal JSONL append-only
internal/httpapi     router, middleware, handlers REST
internal/web         embed de la SPA
web/                 source Vue 3 + Vite (build séparé -> internal/web/dist)
```

## Développement

Prérequis : **Go >= 1.24** (contrainte de l'AWS SDK v2). Si le `go` du système est
plus ancien, installer une toolchain en espace utilisateur dans `~/go-sdk/go` — le
Makefile la détecte automatiquement.

```bash
make web-build        # build la SPA Vue -> internal/web/dist (à faire avant make build)
make build            # build binaire (embarque internal/web/dist via go:embed)
make test             # tests unitaires (normaliseur, etc.) — zéro dépendance externe
make test-integration # tests d'intégration contre MinIO (tag `integration`)
make minio-up         # lance MinIO local (docker compose)
make run              # lance le serveur en local
```

Ordre : **`make web-build` puis `make build`** (le binaire embarque `internal/web/dist`).
Le `Dockerfile` multi-stage enchaîne les deux automatiquement. En dev frontend,
`cd web && npm run dev` sert la SPA sur :5173 et proxifie `/api` vers le binaire Go (:8080).

L'UI (login, sélection compte/bucket, vue drift + diff colorisé, éditeur JSON,
application avec modale de confirmation) est servie par le binaire à la racine `/`.

## Backends (providers)

Un compte a un `type` qui détermine le backend et le modèle de cibles :

| type | backend | cibles (`group`) | objets (`kind`) | suppression |
|---|---|---|---|---|
| `s3` (défaut) | S3-compatible (AWS, MinIO, OVH High Performance) | **buckets** | policy + cors | oui |
| `ovhapi` | API OVH Public Cloud | **utilisateurs** (par nom lisible) | policy | non (l'API OVH ne le permet pas) |

⚠️ **OVH standard** : l'offre Object Storage standard d'OVH n'implémente pas les bucket policies S3
(`GetBucketPolicy` → 501). Les droits s'y gèrent par des *user access policies* attachées aux
utilisateurs via l'API OVH (`type: ovhapi`). L'UI adapte automatiquement cibles/objets/actions au type.

## Convention du dépôt déclaratif (état désiré)

Le segment `<group>` dépend du provider (`buckets` pour s3, `users` pour ovhapi) :

```
<repo>/accounts/<accountID>/<group>/<target>/policy.json
                                             /cors.json          # s3 uniquement
```

Exemples :

```
accounts/aws-prod/buckets/assets-prod/policy.json       # bucket policy S3
accounts/aws-prod/buckets/assets-prod/cors.json         # CORS
accounts/ovh-bluspark/users/bluspark-prod/policy.json   # user access policy OVH
```

`accountID` est une **clé logique** ; le mapping `accountID -> {type, endpoint/serviceName, refs de creds}`
vit dans la config de l'app, jamais dans le repo. Pour `ovhapi`, `<target>` est le **nom lisible** de
l'utilisateur (description OVH), mappé en interne vers son userId. **Un fichier absent = non géré**
(jamais « supprimer ») : la suppression est une action explicite.

## Write-back git

Depuis l'UI (« Enregistrer le live → git » / « l'éditeur → git »), s3ctl écrit le document dans le dépôt
sur une **branche dédiée** (`s3ctl/<compte>-<group>-<target>-<kind>-<ts>`), commit, puis **push** +
ouverture de **PR** best-effort si `git.provider: github` (+ `repoOwner`/`repoName` ou déduits de
`repoUrl`) et un token sont configurés. Sans remote/provider, le commit local est créé et rapporté.

Un **auto-pull paresseux** rafraîchit le dépôt avant un calcul de drift si le dernier pull date de plus
de `git.pullTtlSeconds` (défaut 600 s ; `< 0` = désactivé, refresh manuel seulement via le bouton ↻).

## Déploiement (Docker & Helm)

### Image conteneur

Dockerfile multi-stage (`deploy/docker/Dockerfile`) : build SPA (Node) → build Go (embed) → runtime
**distroless non-root**. Build depuis la racine du repo :

```bash
docker build -f deploy/docker/Dockerfile -t s3ctl:dev .
docker run --rm -p 8080:8080 \
  -v $PWD/config.yaml:/etc/s3ctl/config.yaml:ro --tmpfs /data:rw,mode=1777 \
  -e S3CTL_ADMIN_PASSWORD=… -e S3CTL_SESSION_SECRET=… s3ctl:dev
```

Config attendue en `/etc/s3ctl/config.yaml` (`S3CTL_CONFIG`) ; audit + cache git écrits sous `/data`
(`S3CTL_AUDIT_LOG`). Santé : `GET /healthz`. Version : `GET /version`.

### Chart Helm

Chart autonome sous `deploy/helm/s3ctl` (compatible ArgoCD). La config s3ctl est rendue dans un
**ConfigMap** (`values.config`) ; les **secrets** (mots de passe, token git, clés OVH/S3) sont injectés
via `envFrom` depuis un **Secret existant** (recommandé : Vault / External Secrets) dont les clés
correspondent aux `*Env` de la config :

```bash
helm install s3ctl deploy/helm/s3ctl \
  --set-json 'config.accounts=[{"id":"ovh-prod","type":"ovhapi","endpointApi":"ovh-eu","serviceName":"…","appKeyEnv":"OVH_APPLICATION_KEY","appSecretEnv":"OVH_APPLICATION_SECRET","consumerKeyEnv":"OVH_CONSUMER_KEY"}]' \
  --set config.git.repoUrl=https://github.com/org/policies-repo \
  --set secret.existingSecret=s3ctl-secrets
```

Points notables : pas de **limit CPU** (limite mémoire uniquement), `readOnlyRootFilesystem`, volume
`/data` en `emptyDir` par défaut (`persistence.enabled` pour un PVC), Ingress/HPA optionnels. Voir
`deploy/helm/s3ctl/values.yaml`.
