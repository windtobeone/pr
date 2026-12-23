# Stage 1: Build Vue 3 + TypeScript + xterm.js frontend
FROM node:20-alpine AS frontend-builder
WORKDIR /frontend
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# Stage 2: Build Go backend with embedded frontend dist
FROM golang:1.26-alpine AS backend-builder
WORKDIR /backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN rm -rf internal/server/dist/*
COPY --from=frontend-builder /frontend/dist ./internal/server/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.Version=${VERSION}" -o /netops-bastion ./cmd/server

# Stage 3: Minimal production runtime
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget && mkdir -p /app/data/transcripts
WORKDIR /app
COPY --from=backend-builder /netops-bastion /usr/local/bin/netops-bastion

ENV LISTEN_ADDR=127.0.0.1:8080 \
    DATA_DIR=/app/data

VOLUME ["/app/data"]
EXPOSE 8080 9443

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1

ENTRYPOINT ["/usr/local/bin/netops-bastion"]

