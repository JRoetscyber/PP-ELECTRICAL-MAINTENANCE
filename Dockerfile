# syntax=docker/dockerfile:1

# --- Stage 1: Build ---
FROM golang:1.26-alpine AS builder

WORKDIR /src

# Download dependencies first for better layer caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and compile static binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /app/server ./cmd/server

# --- Stage 2: Minimal Runtime ---
FROM alpine:3.20

RUN apk add --no-cache ca-certificates wget tzdata \
    && addgroup -S appgroup \
    && adduser -S appuser -G appgroup

WORKDIR /app

# Copy compiled binary and static assets
COPY --from=builder /app/server /app/server
COPY static/ /app/static/

# Create runtime directories for SQLite data and file uploads
RUN mkdir -p /app/data /app/uploads \
    && chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://localhost:8080/healthz >/dev/null || exit 1

CMD ["/app/server"]
