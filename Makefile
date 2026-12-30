.DEFAULT_GOAL := help

.PHONY: help
help: ## Show the available commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  %-11s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: up
up: ## Build the service and start everything in Docker
	docker compose up --build --detach --wait

.PHONY: logs
logs: ## Follow the logs of the service
	docker compose logs --follow app

.PHONY: down
down: ## Stop everything and keep the PostgreSQL data
	docker compose down

.PHONY: reset
reset: ## Stop everything and delete all data
	docker compose down --volumes

.PHONY: create-user
create-user: ## Create a user, for example: make create-user EMAIL=stef@example.com
	@docker compose run --rm app create-user --email "$(EMAIL)"

.PHONY: test
test: ## Run all tests in Docker with the race detector
	docker compose run --rm --build test

.PHONY: lint
lint: ## Run the linter
	golangci-lint run

.PHONY: fmt
fmt: ## Format the code
	golangci-lint fmt
