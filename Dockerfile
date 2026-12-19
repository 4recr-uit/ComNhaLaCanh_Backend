# syntax=docker/dockerfile:1
ARG GO_IMAGE=golang:1.26-alpine3.25
ARG RUNTIME_IMAGE=alpine:3.25

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS builder
ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download && go mod verify

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/import ./cmd/import && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM ${RUNTIME_IMAGE} AS runtime

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S appgroup && \
    adduser -u 10001 -S -G appgroup -h /app -s /sbin/nologin appuser

WORKDIR /app

COPY --from=builder --chown=root:root --chmod=0555 /out/api /app/api
COPY --from=builder --chown=root:root --chmod=0555 /out/import /app/import
COPY --from=builder --chown=root:root --chmod=0555 /out/migrate /app/migrate
COPY --chown=root:root data/seed.json /app/data/seed.json
COPY --chown=root:root migrations/*.sql /app/migrations/

# Directories need search permission even when the files are read-only.
RUN chown root:root /app /app/data /app/migrations && \
    chmod 0555 /app /app/data /app/migrations && \
    chmod 0444 /app/data/seed.json /app/migrations/*.sql

USER 10001:10001

# Fail the build if the runtime user cannot enumerate and open the assets.
RUN cat /app/data/seed.json /app/migrations/*.sql > /dev/null

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/app/api", "-healthcheck"]

ENTRYPOINT ["/app/api"]
