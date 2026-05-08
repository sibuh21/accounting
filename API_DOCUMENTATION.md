# Accounting API Documentation

## Overview

This is a comprehensive double-entry bookkeeping system API that provides endpoints for managing accounts, journal entries, and generating financial reports. The API follows REST principles and includes comprehensive Swagger/OpenAPI documentation.

## 🚀 Quick Start

### Prerequisites
- Go 1.21 or higher
- PostgreSQL database
- Make (for using Makefile commands)

### Setup and Run

1. **Clone and setup the project:**
   ```bash
   git clone <repository-url>
   cd accounting
   make setup
   ```

2. **Generate Swagger documentation:**
   ```bash
   make swagger
   ```

3. **Start the server:**
   ```bash
   make run
   ```

4. **Access the API documentation:**
   - Swagger UI: http://localhost:8080/swagger/index.html
   - Health Check: http://localhost:8080/health

## 📚 API Documentation

### Swagger/OpenAPI

The API is fully documented using Swagger/OpenAPI 3.0 specification. The interactive documentation is available at `/swagger/index.html` when the server is running.

**Features:**
- Interactive API explorer
- Request/response examples
- Schema definitions
- Error code documentation
- Authentication information

### Available Endpoints

#### 🏥 Health & Documentation
- `GET /health` - Health check endpoint
- `GET /swagger/*` - Swagger documentation UI

#### 📊 Account Management
- `POST /v1/accounts` - Create a new account
- `GET /v1/accounts` - List all accounts
- `GET /v1/accounts/{id}` - Get account by ID
- `PUT /v1/accounts/{id}` - Update account information
- `DELETE /v1/accounts/{id}` - Deactivate account (soft delete)

#### 📝 Journal Entries
- `POST /v1/entries` - Create and post journal entry
- `GET /v1/entries` - List journal entries (with pagination)
- `POST /v1/entries/{id}/reverse` - Reverse a journal entry

#### 📈 Financial Reports
- `GET /v1/reports/trial-balance` - Generate trial balance
- `GET /v1/reports/income-statement` - Generate income statement (P&L)
- `GET /v1/reports/balance-sheet` - Generate balance sheet
- `GET /v1/reports/account-ledger/{id}` - Generate account ledger

#### 🔒 Period Closing
- `POST /v1/closing` - Perform month-end closing

## 🛠️ Development Commands

The project includes a comprehensive Makefile with the following commands:

### Documentation
```bash
make swagger          # Generate Swagger documentation
make swagger-clean    # Clean generated Swagger files
make swagger-install  # Install swag tool
```

### Development
```bash
make dev             # Start development server with hot reload
make run             # Build and run the application
make build           # Build the application
make quick           # Quick workflow: format, generate docs, run
```

### Code Quality
```bash
make fmt             # Format code
make vet             # Run go vet
make lint            # Run golangci-lint
make check           # Run all code quality checks
```

### Testing
```bash
make test            # Run tests
make test-coverage   # Run tests with coverage report
```

### Utilities
```bash
make help            # Show all available commands
make endpoints       # Show API endpoints
make status          # Show project status
make setup           # Setup development environment
make clean           # Clean build artifacts
make clean-all       # Clean all generated files
```

## 📋 Request/Response Examples

### Create Account
```bash
curl -X POST http://localhost:8080/v1/accounts \
  -H "Content-Type: application/json" \
  -d '{
    "code": "1000",
    "name": "Cash",
    "type": "Asset",
    "description": "Main cash account"
  }'
```

**Response:**
```json
{
  "success": true,
  "data": {
    "id": "550e8400-e29b-41d4-a716-446655440000",
    "code": "1000",
    "name": "Cash",
    "type": "Asset",
    "normal_balance": "debit",
    "balance": 0,
    "created_at": "2023-01-01T00:00:00Z",
    "updated_at": "2023-01-01T00:00:00Z"
  },
  "message": "Account created successfully"
}
```

### Create Journal Entry
```bash
curl -X POST http://localhost:8080/v1/entries \
  -H "Content-Type: application/json" \
  -d '{
    "date": "2023-01-01T00:00:00Z",
    "description": "Initial cash deposit",
    "reference": "DEP-001",
    "lines": [
      {
        "account_id": "550e8400-e29b-41d4-a716-446655440000",
        "debit": 1000.00,
        "credit": 0.00,
        "description": "Cash received"
      },
      {
        "account_name": "Owner Capital",
        "debit": 0.00,
        "credit": 1000.00,
        "description": "Owner investment"
      }
    ]
  }'
```

### Get Trial Balance
```bash
curl http://localhost:8080/v1/reports/trial-balance
```

**Response:**
```json
{
  "success": true,
  "data": {
    "accounts": [
      {
        "code": "1000",
        "name": "Cash",
        "type": "Asset",
        "balance": 1000.00
      }
    ],
    "total_debits": 1000.00,
    "total_credits": 1000.00,
    "is_balanced": true,
    "generated_at": "2023-01-01T00:00:00Z"
  }
}
```

## 🔧 Error Handling

The API uses structured error responses with specific error codes:

### Error Response Format
```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Validation failed",
    "details": {
      "field": "account_code",
      "validation_message": "Account code is required"
    }
  },
  "trace_id": "1234567890"
}
```

### Common Error Codes
- `VALIDATION_ERROR` - Input validation failed
- `BUSINESS_RULE_VIOLATION` - Business logic violation
- `ACCOUNT_NOT_FOUND` - Account does not exist
- `UNBALANCED_ENTRY` - Journal entry debits ≠ credits
- `DATABASE_ERROR` - Database operation failed
- `INTERNAL_ERROR` - Internal server error

### HTTP Status Codes
- `200` - Success
- `201` - Created
- `400` - Bad Request (validation error)
- `404` - Not Found
- `422` - Unprocessable Entity (business rule violation)
- `500` - Internal Server Error

## 🏗️ Architecture

### Domain Models
- **Account**: Chart of accounts with hierarchy support
- **JournalEntry**: Double-entry transactions with validation
- **EntryLine**: Individual debit/credit lines
- **FiscalPeriod**: Period management for closing
- **AuditLog**: Comprehensive audit trail

### Key Features
- ✅ Double-entry bookkeeping validation
- ✅ Account hierarchy support
- ✅ Comprehensive error handling
- ✅ Structured logging and audit trails
- ✅ Financial reporting (Trial Balance, P&L, Balance Sheet)
- ✅ Month-end closing procedures
- ✅ Request validation and sanitization
- ✅ Performance monitoring
- ✅ Graceful shutdown handling

### Database Schema
- PostgreSQL with proper indexing
- UUID primary keys
- Audit trail tables
- Balance history tracking
- Fiscal period management

## 🔒 Security

- Input validation and sanitization
- SQL injection prevention
- Rate limiting
- CORS protection
- Security headers
- Comprehensive audit logging
- Error message sanitization

## 📊 Monitoring

- Structured JSON logging
- Performance metrics
- Business event tracking
- Health check endpoints
- Request tracing with trace IDs
- Error rate monitoring

## 🚀 Deployment

### Docker Support
```bash
make docker-build    # Build Docker image
make docker-run      # Run Docker container
make docker-stop     # Stop Docker container
```

### Production Checklist
- [ ] Configure database connection
- [ ] Set up environment variables
- [ ] Configure logging levels
- [ ] Set up monitoring and alerting
- [ ] Configure backup procedures
- [ ] Set up SSL/TLS certificates
- [ ] Configure rate limiting
- [ ] Set up health checks

## 📝 Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Run `make check` to ensure code quality
5. Run `make test` to ensure tests pass
6. Update documentation if needed
7. Submit a pull request

## 📄 License

This project is licensed under the MIT License - see the LICENSE file for details.

## 🆘 Support

For support and questions:
- Check the Swagger documentation at `/swagger/index.html`
- Review the API examples above
- Check the error codes and troubleshooting guide
- Open an issue in the repository

---

**Happy Accounting! 📊✨**