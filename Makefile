.PHONY: up down test

up:
	docker compose up --build -d

down:
	docker compose down

test:
	cd services/inference && uv run pytest -q
	cd services/lightbulb && uv run pytest -q
	cd packages/serving-client && uv run pytest -q
