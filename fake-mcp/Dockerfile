FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /fake-mcp .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /fake-mcp /usr/local/bin/fake-mcp
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/fake-mcp"]
