# Security Policy

## Supported versions

s3ctl is pre-1.0 and evolving quickly. Security fixes are applied to the latest
`main` and the most recent tagged release only.

| Version | Supported |
|---|---|
| `main` (latest) | ✅ |
| older tags | ❌ |

## Reporting a vulnerability

**Please do not report security vulnerabilities through public GitHub issues,
discussions, or pull requests.**

Instead, use GitHub's private vulnerability reporting:

1. Go to the **[Security tab](https://github.com/Guss4241/s3ctl/security)** of
   the repository.
2. Click **"Report a vulnerability"** to open a private advisory visible only to
   the maintainers.

Please include, as far as you can:

- the type of issue (e.g. authentication bypass, secret exposure, SSRF, path
  traversal, privilege escalation via a crafted policy);
- the affected component/file and version or commit;
- step-by-step reproduction instructions and a proof of concept if possible;
- the impact and any suggested mitigation.

You can expect an initial acknowledgement within a few days. We will keep you
informed of progress and coordinate a disclosure timeline with you once a fix is
available.

## Scope and threat model

s3ctl mutates **live access control** on S3 buckets and OVH user policies, so its
security posture is a core feature, not an afterthought. Areas of particular
interest for reports:

- **Secret handling.** Credentials (S3 keys, OVH API tokens, git tokens) are
  resolved from environment variables referenced by `*Env` config fields. They
  must never be logged, returned by the API, embedded in git commits, or written
  to the audit journal (which stores hashes, not documents). A path that leaks a
  secret is a vulnerability.
- **Authentication & session.** Local auth with an HMAC-signed session cookie and
  CSRF protection on mutations. Report any bypass, fixation, or CSRF gap.
- **Apply flow integrity.** The preview→confirmToken→apply flow re-fetches live
  state and rejects stale/concurrent changes (409). Report any way to apply a
  change without an explicit, matching confirmation on a shown diff.
- **Policy safety.** Ways to trick the normalizer into hiding a real drift, or to
  push an unexpectedly permissive policy through the confirmation flow.

## Out of scope

- The security of the S3/OVH backends themselves.
- Misconfiguration of secrets by the operator (e.g. committing a real
  `config.yaml` with inline secrets — s3ctl reads secrets from env by design).
- Denial of service from deliberately excessive input on a self-hosted instance.

## Good hygiene when using s3ctl

- Inject all secrets via Kubernetes Secrets / Vault / External Secrets — never
  commit them. This repository's `.gitignore`/`.dockerignore` exclude local
  config and env files by default.
- Run the container as the provided non-root, read-only-rootfs user.
- Restrict network access to the OVH/S3 endpoints and the git remote.
