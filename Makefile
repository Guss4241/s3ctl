BINARY      := bin/s3ctl
PKG         := ./...

# Go >= 1.24 requis (contrainte de l'AWS SDK v2). Si une toolchain a été
# installée en espace utilisateur dans ~/go-sdk/go, on l'utilise ; sinon `go`
# du PATH. L'environnement n'autorisant pas le téléchargement auto de toolchain,
# on force GOTOOLCHAIN=local une fois qu'un go >= 1.24 est disponible.
GO          ?= $(shell if [ -x "$$HOME/go-sdk/go/bin/go" ]; then echo "$$HOME/go-sdk/go/bin/go"; else echo go; fi)
export GOTOOLCHAIN := local

.PHONY: all build run test test-integration cover vet fmt tidy web-build minio-up minio-down clean

all: build

## build: compile le binaire (embarque internal/web/dist si présent)
build:
	CGO_ENABLED=0 $(GO) build -o $(BINARY) ./cmd/s3ctl

## run: lance le serveur en local
run:
	$(GO) run ./cmd/s3ctl

## test: tests unitaires (zéro dépendance externe)
test:
	$(GO) test $(PKG)

## test-integration: tests d'intégration contre MinIO (nécessite `make minio-up`)
test-integration:
	$(GO) test -tags=integration $(PKG)

## cover: couverture des tests unitaires
cover:
	$(GO) test -coverprofile=coverage.out $(PKG)
	$(GO) tool cover -func=coverage.out

vet:
	$(GO) vet $(PKG)

fmt:
	$(GO) fmt $(PKG)

tidy:
	$(GO) mod tidy

## web-build: build la SPA Vue vers internal/web/dist
web-build:
	cd web && npm ci && npm run build

## minio-up / minio-down: MinIO local pour les tests d'intégration
minio-up:
	docker compose -f deploy/docker-compose.yaml up -d minio

minio-down:
	docker compose -f deploy/docker-compose.yaml down

clean:
	rm -rf bin dist coverage.out
