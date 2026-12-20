.DEFAULT_GOAL := help
GOBIN ?= $(HOME)/.local/bin

.PHONY: help build install test vet fmt verify-fmt verify update-goldens check plan clean

help: ## Show available targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

build: ## Build bin/harnessy
	go build -o bin/harnessy .

install: ## Install to ~/.local/bin (override with GOBIN)
	GOBIN="$(GOBIN)" go install .

test: ## Run the Go test suite
	go test ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format Go files
	go fmt ./...

verify-fmt: ## List unformatted Go files and fail if any are found
	@files=$$(gofmt -l .) || exit 1; \
	if test -n "$$files"; then echo "$$files"; exit 1; fi

verify: verify-fmt vet test ## Check formatting, vet and test

update-goldens: ## Regenerate CLI golden fixtures
	go test ./cmd -update

check: ## Validate the current Harnessy configuration without writing
	go run . check

plan: ## Preview changes for all configured harnesses without writing
	go run . plan

clean: ## Remove the local build
	rm -f bin/harnessy
