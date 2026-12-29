.DEFAULT_GOAL := help

# Passes the variables in .env, if it exists, to the command that follows.
LOAD_ENV = set -a; [ ! -f .env ] || . ./.env; set +a;

.PHONY: help
help: ## Show the available commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  %-8s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build the binary into bin/
	go build -o bin/company-service ./cmd/company-service

.PHONY: run
run: ## Run the service locally
	$(LOAD_ENV) go run ./cmd/company-service serve

.PHONY: up
up: ## Start PostgreSQL in Docker
	docker compose up -d --wait

.PHONY: down
down: ## Stop PostgreSQL and keep its data
	docker compose down

.PHONY: reset
reset: ## Stop PostgreSQL and delete its data
	docker compose down --volumes

.PHONY: migrate
migrate: ## Apply the database migrations
	$(LOAD_ENV) go run ./cmd/company-service migrate

.PHONY: test
test: ## Run all tests with the race detector
	go test -race ./...

.PHONY: lint
lint: ## Run the linter
	golangci-lint run

.PHONY: fmt
fmt: ## Format the code
	golangci-lint fmt
