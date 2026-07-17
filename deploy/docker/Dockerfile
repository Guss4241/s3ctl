# syntax=docker/dockerfile:1
#
# Image s3ctl — multi-stage : build SPA (Vue/Vite) -> build Go (embed) -> runtime distroless.
# Build depuis la racine du repo :
#   docker build -f deploy/docker/Dockerfile -t s3ctl:dev .

# ── Stage 1 : build de la SPA Vue vers internal/web/dist ─────────────────────
FROM node:22-alpine AS web
WORKDIR /src
# Cache des deps : on copie d'abord les manif, puis on installe.
COPY web/package.json web/package-lock.json ./web/
RUN cd web && npm ci --no-audit --no-fund
# Puis les sources front + le dossier cible (vite outDir = ../internal/web/dist).
COPY web/ ./web/
RUN mkdir -p internal/web/dist && cd web && npm run build

# ── Stage 2 : build du binaire Go (embarque internal/web/dist) ───────────────
FROM golang:1.25-alpine AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-trimpath
WORKDIR /src
# Cache des modules.
COPY go.mod go.sum ./
RUN go mod download
# Sources + assets front buildés (remplacent le placeholder index.html).
COPY . .
COPY --from=web /src/internal/web/dist/ ./internal/web/dist/
ARG VERSION=docker
RUN go build -ldflags="-s -w -X main.version=${VERSION}" -o /out/s3ctl ./cmd/s3ctl

# ── Stage 3 : image runtime minimale (non-root, sans shell) ──────────────────
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/s3ctl /app/s3ctl
# Config montée en lecture seule (ConfigMap) ; /data (audit + cache git) monté inscriptible.
ENV S3CTL_CONFIG=/etc/s3ctl/config.yaml \
    S3CTL_AUDIT_LOG=/data/audit.jsonl \
    S3CTL_COOKIE_SECURE=true
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/s3ctl"]
