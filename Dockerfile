# syntax=docker/dockerfile:1

# Build stage
FROM golang:1.25-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/run ./cmd/run

# Runtime stage
FROM alpine:3.19 AS runtime

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -H -u 10001 appuser

WORKDIR /app
COPY --from=builder /out/run ./
RUN chown -R appuser:appuser /app

USER appuser

EXPOSE 8080 8090

CMD ["/app/run", "/app/config.yaml"]
