FROM golang:1.27.5-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -mod=readonly -o /out/ ./cmd/...

FROM alpine:3.23 AS runtime
RUN test -s /etc/ssl/certs/ca-certificates.crt
WORKDIR /app
USER 65532:65532

FROM runtime AS fake-upstream
COPY --from=build /out/fake-upstream /usr/local/bin/
ENTRYPOINT ["fake-upstream"]

FROM runtime AS gateway
COPY --from=build /out/aits /usr/local/bin/
COPY configs/aits.yaml configs/aits.yaml
ENTRYPOINT ["aits"]
CMD ["serve"]
