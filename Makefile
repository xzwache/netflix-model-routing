.PHONY: up down test

# Local development database from compose.yaml
DATABASE_URL ?= postgresql+psycopg://serving:serving@localhost:5432/serving

up:
	docker compose up --build -d

down:
	docker compose down

test:
	cd services/inference && uv run pytest -q
	cd services/lightbulb && uv run pytest -q
	cd packages/serving-client && uv run pytest -q
	docker compose up -d --wait postgres
	cd services/control-plane && DATABASE_URL=$(DATABASE_URL) uv run pytest -q
