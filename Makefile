.PHONY: env up down test evals generations api web

# Create .env files from all .env.example files
env:
	bash scripts/copy-env.sh

# Build and start everything
up: env
	docker compose up -d --build --wait

# Stop everything, data is kept
down:
	docker compose down

# All tests, Docker must be running: the API gets a temporary Postgres and Redis
test:
	cd services/payments && go test ./...
	bash scripts/test-api.sh
	cd apps/web && npm ci && npx tsc --noEmit && npm test
	docker build -q -t litematic-ai-ai-test --target test -f services/ai/Dockerfile . && docker run --rm litematic-ai-ai-test

# Check what the model builds, the model must be running. For example: make evals ARGS="--only house --runs 3"
evals: env
	docker build -q -t litematic-ai-evals --target evals -f services/ai/Dockerfile .
	docker compose run --rm evals $(ARGS)

# Why recent builds failed or cost much: every answer of the model. For example: make generations ARGS=3f2a
generations:
	bash scripts/generations.sh $(ARGS)

# Run the API outside Docker, against the other services from compose
api: env
	PAYMENTS_WEBHOOK_URL=http://host.docker.internal:8080/api/payments/webhook docker compose up -d --wait postgres rabbitmq payments keycloak redis rustfs
	docker compose stop api
	cd services/api && set -a && . ../../.env && . ./.env && set +a && go run .

# Run the client with hot reload on http://localhost:5173, the API must be running
web:
	cd apps/web && npm install && npm run dev
