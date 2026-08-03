.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: test ## Build the binary to ../backupctl (drive root)
	@mkdir -p bin
	@go build -o ./bin/backupctl ./...

.PHONY: test
test: ## Run the test suite
	@go test ./...

.PHONY: lint
lint: ## Run go vet, golangci-lint run, and golangci-lint fmt (check only)
	@go vet ./...
	@golangci-lint run
	@golangci-lint fmt

.PHONY: deps
deps: ## Tidy module dependencies
	@go mod tidy

.PHONY: clean
clean: ## Remove the built binary
	@rm -f ./bin/backupctl
