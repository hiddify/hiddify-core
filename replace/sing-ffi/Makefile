.PHONY: build test fmt lint lint_install

export GOTOOLCHAIN := local
unexport GOROOT

build:
	go build -o bin/ ./cmd/...

test:
	go test -race ./...

fmt:
	@golangci-lint fmt

lint:
	go mod tidy -diff
	golangci-lint run ./...

lint_install:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
