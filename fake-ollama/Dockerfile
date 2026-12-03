FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /fake-ollama .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget \
  && adduser -D -H -u 10001 uniflot
COPY --from=build /fake-ollama /usr/local/bin/fake-ollama
USER uniflot
EXPOSE 11434
HEALTHCHECK --interval=10s --timeout=3s --start-period=3s --retries=3 \
  CMD wget -qO- http://127.0.0.1:11434/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/fake-ollama"]
