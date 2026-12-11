FROM golang:1.25-alpine AS builder
WORKDIR /src
ENV GOTOOLCHAIN=auto

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/listener ./cmd/listener

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 appuser
WORKDIR /app

COPY --from=builder /out/api /usr/local/bin/api
COPY --from=builder /out/listener /usr/local/bin/listener
COPY --chown=appuser:appuser migrations /app/migrations

USER appuser
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/api"]
