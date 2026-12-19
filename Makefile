.PHONY: env up down test api web

# Create .env files from all .env.example files
env:
	bash scripts/copy-env.sh

# Build and start everything
up: env
	docker compose up -d --build --wait

# Stop everything, data is kept
down:
	docker compose down

test:
	cd services/api && go test ./...
	cd apps/web && npm ci && npx tsc --noEmit && npm test

# Run the API outside Docker, against Postgres from compose
api: env
	docker compose up -d --wait postgres
	docker compose stop api
	cd services/api && set -a && . ./.env && set +a && go run .

# Run the client with hot reload on http://localhost:5173, the API must be running
web:
	cd apps/web && npm install && npm run dev
