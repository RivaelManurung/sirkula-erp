# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder
WORKDIR /src

RUN apk add --no-cache ca-certificates git

COPY api/go.mod api/go.sum ./
RUN go mod download

COPY api/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/restore ./cmd/restore

FROM alpine:3.21 AS runner
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 sirkula

WORKDIR /app
COPY --from=builder /out/server /usr/local/bin/server
COPY --from=builder /out/worker /usr/local/bin/worker
COPY --from=builder /out/migrate /usr/local/bin/migrate
COPY --from=builder /out/restore /usr/local/bin/restore

RUN mkdir -p /backups /backups-offsite && chown sirkula:sirkula /backups /backups-offsite
USER sirkula

EXPOSE 4600
CMD ["/usr/local/bin/server"]
