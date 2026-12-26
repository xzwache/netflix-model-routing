from collections.abc import Callable
from contextlib import asynccontextmanager

from fastapi import FastAPI, HTTPException, Request, Response
from prometheus_client import generate_latest, CONTENT_TYPE_LATEST
from pydantic import BaseModel, field_validator
from pydantic_settings import BaseSettings
from inference.metrics import LATENCY, REQUESTS
import logging

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)


def keep_order(items: list[int]) -> list[int]:
    return items


def reverse_order(items: list[int]) -> list[int]:
    return items[::-1]


# Stand-ins for real ranking models.
MODELS: dict[str, Callable[[list[int]], list[int]]] = {
    "v1": keep_order,
    "v2": reverse_order,
}


class Settings(BaseSettings):
    model_ids: set[str]

    @field_validator("model_ids")
    @classmethod
    def check_model_ids(cls, model_ids: set[str]) -> set[str]:
        unknown = model_ids - MODELS.keys()
        if unknown:
            raise ValueError(f"unknown models: {sorted(unknown)}")
        return model_ids


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.settings = Settings()
    yield


app = FastAPI(lifespan=lifespan)


class ObjectiveConfig(BaseModel):
    model_id: str


class RankRequest(BaseModel):
    objective_config: ObjectiveConfig
    items: list[int]


class RankResponse(BaseModel):
    model_version: str
    items: list[int]


class HealthResponse(BaseModel):
    status: str


@app.post("/rank")
async def rank(body: RankRequest, request: Request) -> RankResponse:
    settings: Settings = request.app.state.settings
    model_id = body.objective_config.model_id
    if model_id not in settings.model_ids:
        raise HTTPException(status_code=404, detail="Model is not hosted on this shard")

    try:
        with LATENCY.labels(model=model_id).time():
            ranked = MODELS[model_id](body.items)
    except Exception:
        REQUESTS.labels(model=model_id, status = "error").inc()
        raise

    REQUESTS.labels(model=model_id, status = "ok").inc()
    logger.info(
        "request_id=%s model=%s status=ok",
        request.headers.get("x-request-id", "-"), model_id,
    )
    return RankResponse(model_version = model_id, items = ranked)


@app.get("/healthz")
async def healthz() -> HealthResponse:
    return HealthResponse(status="ok")


@app.get("/metrics")
async def metrics() -> Response:
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)
