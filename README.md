# Kantok Migration Worker

A high-performance PostgreSQL data migration tool that copies and masks data from production to staging environments. Built with Go for speed, reliability, and ease of deployment.

## Features

- **Multiple Trigger Modes**: CLI, REST API, and Scheduled Jobs
- **Data Masking**: Automatic masking of sensitive data (names, emails, phone numbers, etc.)
- **Migration Modes**: Full refresh or incremental sync
- **Transaction Safety**: Rollback support on failures
- **Batch Processing**: Configurable batch sizes for optimal performance
- **Comprehensive Logging**: Structured logging with multiple outputs
- **Health Checks**: Built-in health check endpoints
- **Metadata Tracking**: Track migration history and last sync times

## Architecture

```
Production DB (Read-Only) → Data Reader → Masker → Data Writer → Staging DB (Write)
                                ↓
                         Logger & Metadata
```

## Quick Start

### Prerequisites

- Go 1.21+
- PostgreSQL 12+ (both production and staging)
- Access credentials for both databases

### Installation

1. Clone the repository:
```bash
git clone <repository-url>
cd kantok-migration-worker
```

2. Install dependencies:
```bash
go mod download
```

3. Configure the application:
```bash
cp config/config.yaml.example config/config.yaml
cp .env.example .env
```

4. Edit `config/config.yaml` and `.env` with your database credentials

5. Build the binary:
```bash
go build -o migrate ./cmd/migrate
```

## Configuration

### config.yaml

```yaml
database:
  production:
    host: localhost
    port: 5432
    database: kantoku_production
    user: readonly_user
    password: ${PROD_DB_PASSWORD}
    max_connections: 10
    ssl_mode: disable
  
  staging:
    host: localhost
    port: 5433
    database: kantoku_staging
    user: admin_user
    password: ${STAGING_DB_PASSWORD}
    max_connections: 20
    ssl_mode: disable

migration:
  batch_size: 1000
  concurrency: 5
  mode: incremental
  stop_on_error: false

masking:
  rules:
    - pattern: "*_name"
      method: "Name"
    - pattern: "*_code"
      method: "UUID"
    - table: "user"
      column: "email"
      method: "Email"
  deterministic: true
  seed: "stable-seed"

scheduler:
  enabled: false
  cron: "0 2 * * *"
  mode: incremental

api:
  enabled: true
  port: 8080
  auth_key: ${API_AUTH_KEY}

logging:
  level: info
  output: [console, file]
  file_path: "./logs/migration.log"
```

### Environment Variables

Create `.env` file:
```bash
PROD_DB_PASSWORD=your_production_password
STAGING_DB_PASSWORD=your_staging_password
API_AUTH_KEY=your_api_key_here
```

## Usage

### CLI Mode

#### Run Full Migration
```bash
./migrate run --mode full
```

#### Run Incremental Migration
```bash
./migrate run --mode incremental
```

#### Migrate Specific Tables
```bash
./migrate run --mode incremental --tables user,account,org
```

#### Dry Run (Validation Only)
```bash
./migrate run --mode full --dry-run
```

#### Validate Setup
```bash
./migrate validate
```

### Server Mode (API + Scheduler)

#### Start Server with Both API and Scheduler
```bash
./migrate server --mode all
```

#### Start Only API
```bash
./migrate server --mode api
```

#### Start Only Scheduler
```bash
./migrate server --mode scheduler
```

### REST API

#### Start Migration
```bash
curl -X POST http://localhost:8080/api/v1/migrate \
  -H "X-API-Key: your_api_key" \
  -H "Content-Type: application/json" \
  -d '{
    "mode": "incremental",
    "tables": ["user", "account"],
    "dry_run": false
  }'
```

Response:
```json
{
  "success": true,
  "message": "Migration job started",
  "data": {
    "job_id": "123e4567-e89b-12d3-a456-426614174000"
  }
}
```

#### Check Job Status
```bash
curl -X GET http://localhost:8080/api/v1/migrate/status/{job_id} \
  -H "X-API-Key: your_api_key"
```

#### View Migration History
```bash
curl -X GET http://localhost:8080/api/v1/migrate/history \
  -H "X-API-Key: your_api_key"
```

#### Health Check
```bash
curl -X GET http://localhost:8080/api/v1/health \
  -H "X-API-Key: your_api_key"
```

## Data Masking

The tool supports various masking methods:

| Method | Description | Example |
|--------|-------------|---------|
| `Name` | Generate fake names | John Doe |
| `Email` | Generate fake emails | user@example.com |
| `Phone` | Generate fake phone numbers | +1-555-123-4567 |
| `Company` | Generate fake company names | Acme Corp |
| `UUID` | Generate random UUIDs | 123e4567-e89b... |
| `Address` | Generate fake addresses | 123 Main St |
| `URL` | Generate fake URLs | https://example.com |

### Masking Rules

You can define masking rules by:

1. **Pattern matching**: `*_name`, `*_code`
2. **Specific table.column**: `user.email`, `org.legal_representative`

## Docker Deployment

### Build Docker Image
```bash
docker build -t kantok-migration-worker:latest .
```

### Run with Docker Compose
```bash
docker-compose up -d
```

### View Logs
```bash
docker-compose logs -f migration-worker
```

## Systemd Service

1. Copy the service file:
```bash
sudo cp kantok-migration.service /etc/systemd/system/
```

2. Edit the service file with your credentials:
```bash
sudo nano /etc/systemd/system/kantok-migration.service
```

3. Enable and start the service:
```bash
sudo systemctl daemon-reload
sudo systemctl enable kantok-migration
sudo systemctl start kantok-migration
```

4. Check status:
```bash
sudo systemctl status kantok-migration
```

## Migration Modes

### Full Refresh
- Truncates all tables in staging
- Copies entire dataset from production
- Respects foreign key dependencies
- Best for: Initial setup, major data changes

### Incremental
- Syncs only changed records (based on `last_modified_time`)
- Uses UPSERT for efficient updates
- Best for: Daily syncs, minimal downtime

## Performance Tuning

### Batch Size
Adjust `migration.batch_size` in config:
- Small datasets: 500-1000
- Large datasets: 2000-5000
- Very large: 5000-10000

### Concurrency
Adjust `migration.concurrency` for parallel table processing:
- Conservative: 3-5
- Moderate: 5-10
- Aggressive: 10-20 (ensure adequate connections)

### Connection Pooling
Adjust `max_connections`:
- Production (read-only): 5-10
- Staging (write): 20-50

## Troubleshooting

### Connection Issues
```bash
# Test database connectivity
./migrate validate
```

### Foreign Key Violations
- Check migration order (automatically handled)
- Ensure referential integrity in source data

### Out of Memory
- Reduce `batch_size`
- Lower `concurrency`

### Slow Performance
- Increase `batch_size`
- Check network latency
- Add indexes to staging DB after migration

## Development

### Run Tests
```bash
go test -v ./...
```

### Format Code
```bash
go fmt ./...
```

### Build for Production
```bash
CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o migrate ./cmd/migrate
```

## Project Structure

```
kantok-migration-worker/
├── cmd/
│   └── migrate/           # Main entry point
├── internal/
│   ├── config/            # Configuration management
│   ├── db/                # Database connections & schema
│   ├── reader/            # Data reader
│   ├── masker/            # Data masking
│   ├── writer/            # Data writer
│   ├── migration/         # Migration orchestrator
│   └── logger/            # Structured logging
├── pkg/
│   └── api/               # REST API handlers
├── config/
│   └── config.yaml        # Configuration file
├── Dockerfile
├── docker-compose.yml
└── Makefile
```

## Security Best Practices

1. **Never commit secrets** to the repository
2. Use **environment variables** for credentials
3. Use **read-only user** for production database
4. Enable **SSL/TLS** for database connections in production
5. Rotate **API keys** regularly
6. Audit **migration logs** periodically

## License

MIT

## Support

For issues and questions, please open an issue on GitHub.
