# s3ctl

A **GitOps** control plane for S3 **bucket policies** (JSON) and **CORS**
configuration on S3-compatible object storage (OVH Object Storage, MinIO, AWS
S3). A single Go binary serving an embedded Vue 3 SPA.

The OVHcloud UI is limited for fine-grained access management, so `s3ctl` lets
you:

1. **edit/inject** a policy or CORS JSON document and apply it to a live bucket
   **after a diff + confirmation**;
2. **synchronize** the desired state from a declarative git repository and
   **write back** to it (commit + PR);
3. show the **drift** between the git state (desired) and the live state (S3 API).

A **generic / multi-account** tool. No secret is ever stored: S3 keys and the git
token are injected from the environment (Kubernetes Secrets / Vault upstream).

## Status

Under active development (MVP). See the plan in the project notes.

## Architecture

Single Go binary. The Vue SPA (embedded via `go:embed`) talks to an HTTP/JSON API
(session cookie) which drives internal services. Only two external systems: the
S3 endpoint and the git remote. No database (the audit trail is append-only
JSONL).

```
cmd/s3ctl            entry point
internal/config      YAML config loading + env overlay, secret resolution
internal/s3svc       multi-account S3 client (endpoint + path-style), Get/Put/Delete Policy & CORS
internal/gitsvc      clone/pull/commit/PR + repo layout convention
internal/model       canonical types (policy, cors, drift)
internal/normalize   JSON canonicalization (correctness core) — covered by golden files
internal/driftengine normalize(live) vs normalize(desired) -> DriftResult + unified diff
internal/auth        Authenticator (local MVP; OIDC stubbed)
internal/audit       append-only JSONL journal
internal/httpapi     router, middleware, REST handlers
internal/web         embed of the SPA
web/                 Vue 3 + Vite source (built separately -> internal/web/dist)
```

## Development

Prerequisites: **Go >= 1.24** (AWS SDK v2 constraint). If your system `go` is
older, install a user-space toolchain in `~/go-sdk/go` — the Makefile detects it
automatically. **Node.js >= 20** is needed to build the SPA.

```bash
make web-build        # build the Vue SPA -> internal/web/dist (run before make build)
make build            # build the binary (embeds internal/web/dist via go:embed)
make test             # unit tests (normalizer, etc.) — zero external dependencies
make test-integration # integration tests against MinIO (build tag `integration`)
make minio-up         # spin up local MinIO (docker compose)
make run              # run the server locally
```

Order: **`make web-build` then `make build`** (the binary embeds
`internal/web/dist`). The multi-stage `Dockerfile` chains both automatically. For
frontend work, `cd web && npm run dev` serves the SPA on `:5173` and proxies
`/api` to the Go binary (`:8080`).

The UI (login, account/bucket selection, drift view with colored diff, JSON
editor, apply with a confirmation modal) is served by the binary at the root `/`.

## Backends (providers)

An account has a `type` that determines the backend and the target model:

| type | backend | targets (`group`) | objects (`kind`) | delete |
|---|---|---|---|---|
| `s3` (default) | S3-compatible (AWS, MinIO, OVH High Performance) | **buckets** | policy + cors | yes |
| `ovhapi` | OVH Public Cloud API | **users** (by human-readable name) | policy | no (the OVH API doesn't allow it) |

⚠️ **OVH standard**: OVH's standard Object Storage offering does not implement S3
bucket policies (`GetBucketPolicy` → 501). Access there is managed through *user
access policies* attached to users via the OVH API (`type: ovhapi`). The UI
adapts targets/objects/actions to the account type automatically.

## Declarative repository convention (desired state)

The `<group>` segment depends on the provider (`buckets` for s3, `users` for
ovhapi):

```
<repo>/accounts/<accountID>/<group>/<target>/policy.json
                                             /cors.json          # s3 only
```

Examples:

```
accounts/aws-prod/buckets/assets-prod/policy.json       # S3 bucket policy
accounts/aws-prod/buckets/assets-prod/cors.json         # CORS
accounts/ovh-bluspark/users/bluspark-prod/policy.json   # OVH user access policy
```

`accountID` is a **logical key**; the mapping
`accountID -> {type, endpoint/serviceName, credential refs}` lives in the app
config, never in the repo. For `ovhapi`, `<target>` is the user's
**human-readable name** (OVH description), mapped internally to its userId.
**A missing file = unmanaged** (never "delete"): deletion is an explicit action.

## Git write-back

From the UI ("Save live → git" / "editor → git"), s3ctl writes the document into
the repository on a **dedicated branch**
(`s3ctl/<account>-<group>-<target>-<kind>-<ts>`), commits, then **pushes** and
opens a **PR** best-effort when `git.provider: github` (+ `repoOwner`/`repoName`,
or derived from `repoUrl`) and a token are configured. Without a remote/provider,
the local commit is created and reported.

A **lazy auto-pull** refreshes the repository before a drift computation when the
last pull is older than `git.pullTtlSeconds` (default 600 s; `< 0` disables it,
manual refresh only via the ↻ button).

## Deployment (Docker & Helm)

### Container image

Multi-stage Dockerfile (`deploy/docker/Dockerfile`): build the SPA (Node) → build
Go (embed) → **distroless non-root** runtime. Build from the repository root:

```bash
docker build -f deploy/docker/Dockerfile -t s3ctl:dev .
docker run --rm -p 8080:8080 \
  -v $PWD/config.yaml:/etc/s3ctl/config.yaml:ro --tmpfs /data:rw,mode=1777 \
  -e S3CTL_ADMIN_PASSWORD=… -e S3CTL_SESSION_SECRET=… s3ctl:dev
```

The config is expected at `/etc/s3ctl/config.yaml` (`S3CTL_CONFIG`); the audit log
and git cache are written under `/data` (`S3CTL_AUDIT_LOG`). Health: `GET
/healthz`. Version: `GET /version`.

### Helm chart

Self-contained chart under `deploy/helm/s3ctl` (ArgoCD-compatible). The s3ctl
config is rendered into a **ConfigMap** (`values.config`); **secrets** (admin
password, git token, OVH/S3 keys) are injected via `envFrom` from an **existing
Secret** (recommended: Vault / External Secrets) whose keys match the `*Env`
fields of the config:

```bash
helm install s3ctl deploy/helm/s3ctl \
  --set-json 'config.accounts=[{"id":"ovh-prod","type":"ovhapi","endpointApi":"ovh-eu","serviceName":"…","appKeyEnv":"OVH_APPLICATION_KEY","appSecretEnv":"OVH_APPLICATION_SECRET","consumerKeyEnv":"OVH_CONSUMER_KEY"}]' \
  --set config.git.repoUrl=https://github.com/org/policies-repo \
  --set secret.existingSecret=s3ctl-secrets
```

Notable choices: no **CPU limit** (memory limit only), `readOnlyRootFilesystem`,
a `/data` volume as `emptyDir` by default (`persistence.enabled` for a PVC),
optional Ingress/HPA. See `deploy/helm/s3ctl/values.yaml`.

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and our
[Code of Conduct](CODE_OF_CONDUCT.md). To report a security issue, follow
[SECURITY.md](SECURITY.md) — do not open a public issue.

## License

Released under the [MIT License](LICENSE).
