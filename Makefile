.DEFAULT_GOAL := help

.PHONY: help
help: ## Show the available commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  %-8s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build the binary into bin/
	go build -o bin/company-service ./cmd/company-service

.PHONY: run
run: ## Run the service locally
	go run ./cmd/company-service

.PHONY: test
test: ## Run all tests with the race detector
	go test -race ./...

.PHONY: lint
lint: ## Run the linter
	golangci-lint run

.PHONY: fmt
fmt: ## Format the code
	golangci-lint fmt
