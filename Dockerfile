FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src
COPY admin/package*.json ./
RUN npm ci
COPY admin/index.html admin/tsconfig.json ./
COPY admin/src ./src
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -o /out/ ./cmd/admin ./cmd/mi-shop ./cmd/graph-builder ./cmd/collector ./cmd/importer

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=web /src/dist admin/dist
COPY --from=go /out/ bin/
COPY db/neo4j/ db/neo4j/
ADD db/seed/v2.tar.gz /app/db/seed/
USER 1000:1000
EXPOSE 8090
CMD ["bin/admin"]
