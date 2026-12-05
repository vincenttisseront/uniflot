FROM golang:1.22-alpine
WORKDIR /src
COPY go.mod ./
COPY *.go ./
ENV CGO_ENABLED=0
CMD ["go", "test", "-count=1", "-v", "./..."]
