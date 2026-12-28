.PHONY: build install test lint clean

build:
	go build -ldflags="-s -w" -trimpath -o bin/slk ./cmd/slk

install:
	go install -ldflags="-s -w" -trimpath ./cmd/slk

test:
	go test ./... -race

lint:
	golangci-lint run

clean:
	rm -rf bin
