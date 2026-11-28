.PHONY: help run worker build test race vet fmt tidy web-install web-dev web-build docker-up docker-down docker-logs automation-up clean

help: ## list targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

run: ## start server (web + API + admin + in-process worker); SQLite, no Redis needed
	go run ./cmd/server

worker: ## standalone Asynq worker (needs REDIS_ADDR, server with EMBED_WORKER=false)
	go run ./cmd/worker

build: web-build ## build binaries into ./bin and the admin console into web/dist
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/server ./cmd/server
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/worker ./cmd/worker

test: ## run Go tests
	go test ./...

race: ## run Go tests with the race detector (needs cgo + gcc)
	CGO_ENABLED=1 go test -race -count=1 ./...

vet: ## go vet
	go vet ./...

fmt: ## gofmt
	gofmt -w cmd internal

tidy: ## go mod tidy
	go mod tidy

web-install: ## install admin console dependencies
	cd web && npm install

web-dev: ## admin console dev server (proxies /api to :8080) -> http://localhost:5173/admin/
	cd web && npm run dev

web-build: ## production build of the admin console into web/dist
	cd web && npm install && npm run build

docker-up: ## build and start Go + Postgres + Redis
	docker compose up -d --build

docker-down: ## stop the stack
	docker compose --profile automation down

automation-up: ## start the stack plus n8n (see docs/automation-sop.html)
	docker compose --profile automation up -d --build

docker-logs: ## follow app logs
	docker compose logs -f app

clean: ## remove build artifacts and the local SQLite database (keeps data/n8n)
	rm -rf bin web/dist data/*.db data/*.db-shm data/*.db-wal
