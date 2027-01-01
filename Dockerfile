# Stage 1: Build React SPA
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build static Go binary
FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/internal/webui/dist ./internal/webui/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/naskighi/codeway-mcp/internal/updater.Version=${VERSION}" -o /out/codeway-mcp ./cmd/codeway-mcp

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates nodejs npm python3 py3-pip
COPY --from=ghcr.io/astral-sh/uv:latest /uv /uvx /usr/local/bin/
COPY --from=go-builder /out/codeway-mcp /usr/local/bin/codeway-mcp

VOLUME ["/data"]
EXPOSE 3847 3848

ENV CODEWAY_HOST=0.0.0.0
ENV CODEWAY_ALLOW_REMOTE=true

ENTRYPOINT ["/usr/local/bin/codeway-mcp", "serve", "--data-dir", "/data"]
