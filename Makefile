VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
IMAGE   ?= ghcr.io/gslbme/gslbme-mcp

.PHONY: help build test lint check docs image package demo

help: ## Show this help
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*## /\t/' | expand -t 14

build: ## Build bin/gslbme-mcp and bin/mock-api
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/ ./cmd/...

test: ## Run the tests, with the mock API
	go test -race ./...

lint: ## Run golangci-lint
	golangci-lint run

check: lint test ## Everything to run before a pull request

docs: ## Write docs/tools.md from the code
	go test ./internal/tools -run TestDocs -update

image: ## Build the container image for this machine
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

package: ## Build the files of a release in dist/, for VERSION=v1.2.3
	scripts/package.sh $(VERSION)

demo: build ## Run the mock API, for a try without an account (Ctrl-C to stop)
	bin/mock-api
