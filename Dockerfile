# syntax=docker/dockerfile:1

# Build multi-estágio dos binários do SaaS.
# Uso:
#   docker build --build-arg SERVICE=api    -t amparius-api:dev .
#   docker build --build-arg SERVICE=worker -t amparius-worker:dev .
# Em PowerShell: .\scripts\build.ps1 docker

FROM golang:1.24-alpine AS build

ARG SERVICE=api
ARG BUILD_COMMIT=unknown
WORKDIR /src

COPY go.mod ./
COPY go.sum ./
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w -X github.com/alltomatos/amparius/internal/platform/buildinfo.Commit=${BUILD_COMMIT}" \
    -o /out/service \
    ./cmd/${SERVICE}

# Catálogo de ajuda contextual (ADR 0057): gerado do guia versionado.
# Sem --check aqui: o gate de versão exige git, que não entra no contexto
# de build; o CI roda `build.mjs --check` antes do build da imagem.
FROM node:22-alpine AS help

WORKDIR /src
COPY scripts/help ./scripts/help
COPY docs/userguide ./docs/userguide
COPY docs/design/help-coverage.json ./docs/design/help-coverage.json
COPY web/control-plane/screens.js ./web/control-plane/screens.js
COPY web/staging/app/src/screens.js ./web/staging/app/src/screens.js

RUN node scripts/help/build.mjs

FROM alpine:3.20

RUN addgroup -S amparius && adduser -S -G amparius amparius

WORKDIR /app
COPY --from=build /out/service /usr/local/bin/service
COPY --from=help /src/dist/help ./dist/help
ENV HELP_CATALOG_DIR=/app/dist/help

USER amparius

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/service"]
