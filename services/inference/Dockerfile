FROM python:3.13-slim
COPY --from=ghcr.io/astral-sh/uv:0.13.14 /uv /bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock README.md ./
COPY src ./src
RUN uv sync --frozen --no-dev
CMD ["/app/.venv/bin/uvicorn", "inference.main:app", "--host", "0.0.0.0", "--port", "8001"]
