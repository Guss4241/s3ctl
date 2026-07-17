# Contributing to s3ctl

Thanks for your interest in improving **s3ctl** — a GitOps control plane for S3
bucket policies / CORS and OVH user access policies. Contributions of all kinds
are welcome: bug reports, documentation, tests, and code.

By participating in this project you agree to abide by our
[Code of Conduct](CODE_OF_CONDUCT.md).

## Before you start

- **Search first.** Check the [issues](https://github.com/Guss4241/s3ctl/issues)
  and [pull requests](https://github.com/Guss4241/s3ctl/pulls) to avoid
  duplicating work.
- **Open an issue for anything non-trivial** before writing code, so we can
  agree on the approach. Small fixes (typos, obvious bugs) can go straight to a
  PR.
- **Never commit secrets.** This repository is public. S3 keys, OVH API tokens,
  and git tokens are always injected through the environment (`*Env` config
  fields), never hard-coded or committed. `config.example.yaml` and the
  `*.example` env files are the only config templates that belong in git.

## Development setup

Prerequisites:

- **Go >= 1.24** (required by AWS SDK v2). If your system `go` is older, install
  a user-space toolchain in `~/go-sdk/go` — the `Makefile` detects it
  automatically.
- **Node.js >= 20** and npm (to build the Vue 3 SPA).
- **Docker** (optional, for the MinIO-backed integration tests).

```bash
make web-build         # build the Vue SPA -> internal/web/dist
make build             # build the Go binary (embeds internal/web/dist)
make test              # unit tests (normalizer golden tests, etc.) — no external deps
make test-integration  # integration tests against MinIO (build tag `integration`)
make minio-up          # spin up local MinIO (docker compose)
make run               # run the server locally
```

Build order matters: **`make web-build` then `make build`** (the binary embeds
`internal/web/dist` via `go:embed`). For frontend work, `cd web && npm run dev`
serves the SPA on `:5173` and proxies `/api` to the Go binary on `:8080`.

## Project layout

```
cmd/s3ctl            entry point
internal/config      YAML config + env overlay, secret resolution
internal/normalize   canonical JSON (the correctness core) — covered by golden tests
internal/driftengine normalize(live) vs normalize(desired) -> DriftResult
internal/provider    Provider interface + s3 and ovhapi adapters
internal/gitsvc      clone/pull/commit/PR + repo layout convention
internal/auth        local auth + signed session cookie
internal/audit       append-only JSONL journal
internal/httpapi     router, middleware, REST handlers
internal/web         embed of the built SPA
web/                 Vue 3 + Vite source
deploy/              Dockerfile + Helm chart
```

## Making changes

1. **Fork** the repository and create a topic branch off `main`
   (`git checkout -b fix/short-description`).
2. **Keep changes focused.** One logical change per pull request.
3. **Match the existing style.** Go code is formatted with `gofmt`/`go vet`;
   follow the conventions already present in the file you're editing. Comments
   in this codebase are written in French — keep new comments consistent with
   the file you touch.
4. **Add or update tests.** The normalizer is the heart of the tool: any change
   to canonicalisation must come with golden-file tests
   (`testdata/policies`, `testdata/cors`). New backends/handlers get unit tests.
5. **Update docs** (`README.md`, chart `values.yaml`, this file) when behavior,
   config, or deployment changes.

## Before opening a pull request

Run the local checks and make sure they pass:

```bash
make web-build && make build   # it must compile with the SPA embedded
make test                      # unit tests green
gofmt -l .                     # no formatting diffs (should print nothing)
go vet ./...                   # no vet warnings
helm lint deploy/helm/s3ctl    # if you touched the chart
```

If your change affects the S3/OVH write path, describe how you validated it
(MinIO round-trip, or a gated manual OVH check) — never run destructive tests
against production buckets.

## Pull request expectations

- Fill in the [pull request template](.github/PULL_REQUEST_TEMPLATE.md).
- Reference the issue it closes (`Closes #123`).
- Keep the history clean; a short, imperative commit summary is enough
  (e.g. `normalize: sort Condition values deterministically`).
- Expect review feedback — it's a conversation, not a gate.

## Reporting security issues

**Do not open a public issue for security vulnerabilities.** Follow the process
in [SECURITY.md](SECURITY.md).

## License

By contributing, you agree that your contributions will be licensed under the
[MIT License](LICENSE) that covers this project.
