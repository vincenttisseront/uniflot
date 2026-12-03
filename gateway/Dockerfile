FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /gateway ./cmd/gateway

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget \
  && adduser -D -H -u 10001 uniflot
WORKDIR /app
COPY --from=build /gateway /usr/local/bin/gateway
COPY migrations /app/migrations
RUN chown -R uniflot:uniflot /app
USER uniflot
ENV MIGRATIONS_PATH=/app/migrations
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/gateway"]
