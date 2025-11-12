.PHONY: help build run test clean docker-build docker-run install

help:
	@echo "Available targets:"
	@echo "  build         - Build the binary"
	@echo "  run           - Run the migration (CLI mode)"
	@echo "  server        - Run as server (API + Scheduler)"
	@echo "  test          - Run tests"
	@echo "  clean         - Clean build artifacts"
	@echo "  docker-build  - Build Docker image"
	@echo "  docker-run    - Run with Docker Compose"
	@echo "  install       - Install dependencies"
	@echo "  validate      - Validate migration setup"

build:
	go build -o migrate ./cmd/migrate

run:
	./migrate run --mode incremental

server:
	./migrate server --mode all

validate:
	./migrate validate

test:
	go test -v ./...

clean:
	rm -f migrate
	rm -rf logs/*

docker-build:
	docker build -t kantok-migration-worker:latest .

docker-run:
	docker-compose up -d

docker-stop:
	docker-compose down

install:
	go mod download
	go mod tidy

lint:
	golangci-lint run

format:
	go fmt ./...
