# syntax=docker/dockerfile:1.7

########################
# Stage 1: deps cache  #
########################
FROM golang:1.24.3-alpine AS deps
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download

########################
# Stage 2: build       #
########################
FROM golang:1.24.3-alpine AS builder
WORKDIR /src
COPY --from=deps /go/pkg/mod /go/pkg/mod
COPY . .
# статическая сборка + компактный бинарник
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/taskbot ./...

########################
# Stage 3: runtime     #
########################
FROM alpine:3.20
RUN apk --no-cache add ca-certificates tzdata \
 && adduser -D -g '' appuser
WORKDIR /app

RUN mkdir -p /data && chown -R appuser:appuser /data /app
VOLUME ["/data"]

COPY --from=builder /out/taskbot /app/taskbot
RUN chmod +x /app/taskbot
USER appuser

ENTRYPOINT ["/app/taskbot"]
