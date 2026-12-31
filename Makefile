BINARY := nocomment
VERSION ?= 0.1.0
LDFLAGS := -s -w -X github.com/KarthikGovindan320/nocomment/internal/cli.Version=$(VERSION)

.PHONY: build test vet install clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/nocomment

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/nocomment

clean:
	rm -f $(BINARY) coverage.txt
