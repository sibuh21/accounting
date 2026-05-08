# Makefile for Accounting API

.PHONY: help build run test clean swagger swagger-install deps lint fmt vet check dev docker-build docker-run

# Default target
help: ## Show this help message
	@echo "Accounting API - Available commands:"
	@echo ""
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'
	@echo ""
	@echo "Examples:"
	@echo "  make swagger     # Generate Swagger documentation"
	@echo "  make dev         # Start development server with hot reload"
	@echo "  make build       # Build the application"
	@echo "  make test        # Run tests"

# Variables
APP_NAME := accounting-server
MAIN_FILE := main.go
DOCS_DIR := docs
SWAGGER_OUTPUT := $(DOCS_DIR)/swagger.json $(DOCS_DIR)/swagger.yaml $(DOCS_DIR)/docs.go

# Build commands
build: ## Build the application
	@echo "🔨 Building $(APP_NAME)..."
	@go build -o $(APP_NAME) $(MAIN_FILE)
	@echo "✅ Build completed: $(APP_NAME)"

run: build ## Build and run the application
	@echo "🚀 Starting $(APP_NAME)..."
	@./$(APP_NAME)

dev: ## Start development server (requires air for hot reload)
	@if command -v air > /dev/null; then \
		echo "🔥 Starting development server with hot reload..."; \
		air; \
	else \
		echo "📦 Installing air for hot reload..."; \
		go install github.com/cosmtrek/air@latest; \
		echo "🔥 Starting development server with hot reload..."; \
		air; \
	fi

# Testing
test: ## Run tests
	@echo "🧪 Running tests..."
	@go test -v ./...

test-coverage: ## Run tests with coverage
	@echo "🧪 Running tests with coverage..."
	@go test -v -coverprofile=coverage.out ./...
	@go tool cover -html=coverage.out -o coverage.html
	@echo "📊 Coverage report generated: coverage.html"

# Dependencies
deps: ## Download and tidy dependencies
	@echo "📦 Downloading dependencies..."
	@go mod download
	@go mod tidy
	@echo "✅ Dependencies updated"

# Code quality
lint: ## Run golangci-lint
	@if command -v golangci-lint > /dev/null; then \
		echo "🔍 Running linter..."; \
		golangci-lint run; \
	else \
		echo "📦 Installing golangci-lint..."; \
		go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest; \
		echo "🔍 Running linter..."; \
		golangci-lint run; \
	fi

fmt: ## Format code
	@echo "🎨 Formatting code..."
	@go fmt ./...
	@echo "✅ Code formatted"

vet: ## Run go vet
	@echo "🔍 Running go vet..."
	@go vet ./...
	@echo "✅ Vet completed"

check: fmt vet lint ## Run all code quality checks

# Swagger documentation
swagger-install: ## Install swag tool for generating Swagger docs
	@echo "📦 Installing swag..."
	@go install github.com/swaggo/swag/cmd/swag@latest
	@echo "✅ Swag installed"

swagger: ## Generate Swagger documentation
	@if ! command -v swag > /dev/null; then \
		echo "📦 Installing swag..."; \
		go install github.com/swaggo/swag/cmd/swag@latest; \
	fi
	@echo "📝 Generating Swagger documentation..."
	@swag init -g docs/swagger.go -o docs/ --parseDependency --parseInternal
	@echo "✅ Swagger documentation generated!"
	@echo ""
	@echo "📖 Documentation will be available at: http://localhost:8080/swagger/index.html"
	@echo "🚀 Start the server with: make run"

swagger-clean: ## Clean generated Swagger files
	@echo "🧹 Cleaning Swagger files..."
	@rm -f $(SWAGGER_OUTPUT)
	@echo "✅ Swagger files cleaned"

# CLI commands
cli: ## Build and run CLI
	@echo "🖥️  Building CLI..."
	@go build -o accounting-cli cmd/cli/main.go cmd/cli/helpers.go
	@echo "🚀 Starting CLI..."
	@./accounting-cli

cli-build: ## Build CLI only
	@echo "🖥️  Building CLI..."
	@go build -o accounting-cli cmd/cli/main.go cmd/cli/helpers.go
	@echo "✅ CLI built: accounting-cli"

# Database
db-migrate: ## Run database migrations
	@echo "🗄️  Running database migrations..."
	@go run $(MAIN_FILE) -migrate
	@echo "✅ Migrations completed"

# Docker
docker-build: ## Build Docker image
	@echo "🐳 Building Docker image..."
	@docker build -t $(APP_NAME):latest .
	@echo "✅ Docker image built: $(APP_NAME):latest"

docker-run: ## Run Docker container
	@echo "🐳 Running Docker container..."
	@docker run -p 8080:8080 --name $(APP_NAME) $(APP_NAME):latest

docker-stop: ## Stop Docker container
	@echo "🛑 Stopping Docker container..."
	@docker stop $(APP_NAME) || true
	@docker rm $(APP_NAME) || true

# Cleanup
clean: ## Clean build artifacts
	@echo "🧹 Cleaning build artifacts..."
	@rm -f $(APP_NAME)
	@rm -f accounting-cli
	@rm -f coverage.out coverage.html
	@echo "✅ Cleanup completed"

clean-all: clean swagger-clean ## Clean all generated files
	@echo "🧹 Full cleanup completed"

# Development setup
setup: deps swagger ## Setup development environment
	@echo "🎉 Development environment setup completed!"
	@echo ""
	@echo "Next steps:"
	@echo "  1. Configure your database connection in config/"
	@echo "  2. Run 'make run' to start the server"
	@echo "  3. Visit http://localhost:8080/swagger/index.html for API docs"

# API endpoints info
endpoints: ## Show available API endpoints
	@echo "📋 Available API endpoints:"
	@echo ""
	@echo "  🏥 Health:"
	@echo "    GET    /health                           - Health check"
	@echo "    GET    /swagger/*                        - Swagger documentation"
	@echo ""
	@echo "  📊 Accounts:"
	@echo "    POST   /v1/accounts                      - Create account"
	@echo "    GET    /v1/accounts                      - List accounts"
	@echo "    GET    /v1/accounts/{id}                 - Get account by ID"
	@echo "    PUT    /v1/accounts/{id}                 - Update account"
	@echo "    DELETE /v1/accounts/{id}                 - Deactivate account"
	@echo ""
	@echo "  📝 Journal Entries:"
	@echo "    POST   /v1/entries                       - Create journal entry"
	@echo "    GET    /v1/entries                       - List journal entries"
	@echo "    POST   /v1/entries/{id}/reverse          - Reverse journal entry"
	@echo ""
	@echo "  📈 Reports:"
	@echo "    GET    /v1/reports/trial-balance         - Generate trial balance"
	@echo "    GET    /v1/reports/income-statement      - Generate income statement"
	@echo "    GET    /v1/reports/balance-sheet         - Generate balance sheet"
	@echo "    GET    /v1/reports/account-ledger/{id}   - Generate account ledger"
	@echo ""
	@echo "  🔒 Closing:"
	@echo "    POST   /v1/closing                       - Perform month-end closing"

# Release
release: check test build ## Prepare release (run checks, tests, and build)
	@echo "🎉 Release preparation completed!"
	@echo "📦 Binary: $(APP_NAME)"

# Quick development workflow
quick: fmt swagger run ## Quick development workflow (format, generate docs, run)

# Show project status
status: ## Show project status
	@echo "📊 Project Status:"
	@echo ""
	@echo "  📁 Project: Accounting API"
	@echo "  🏗️  Build: $(shell if [ -f $(APP_NAME) ]; then echo "✅ Built"; else echo "❌ Not built"; fi)"
	@echo "  🖥️  CLI: $(shell if [ -f accounting-cli ]; then echo "✅ Built"; else echo "❌ Not built"; fi)"
	@echo "  📚 Docs: $(shell if [ -f docs/docs.go ]; then echo "✅ Generated"; else echo "❌ Not generated"; fi)"
	@echo "  🐳 Docker: $(shell if docker images -q $(APP_NAME):latest 2>/dev/null; then echo "✅ Image exists"; else echo "❌ No image"; fi)"
	@echo ""
	@echo "  🔧 Tools:"
	@echo "    Go: $(shell go version 2>/dev/null || echo "❌ Not installed")"
	@echo "    Swag: $(shell if command -v swag > /dev/null; then echo "✅ Installed"; else echo "❌ Not installed"; fi)"
	@echo "    Air: $(shell if command -v air > /dev/null; then echo "✅ Installed"; else echo "❌ Not installed"; fi)"
	@echo "    Lint: $(shell if command -v golangci-lint > /dev/null; then echo "✅ Installed"; else echo "❌ Not installed"; fi)"