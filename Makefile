.PHONY: build test lint vet fmt check clean

BINARY := build/nutritiontracker
GOFLAGS :=

build:
	@mkdir -p build
	go build $(GOFLAGS) -o $(BINARY) ./cmd/nutritiontracker

test:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

fmt:
	gofmt -s -w cmd internal

check: vet lint test

clean:
	rm -f $(BINARY)
