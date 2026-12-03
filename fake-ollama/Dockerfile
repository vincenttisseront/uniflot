FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /fake-ollama .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /fake-ollama /usr/local/bin/fake-ollama
EXPOSE 11434
ENTRYPOINT ["/usr/local/bin/fake-ollama"]
