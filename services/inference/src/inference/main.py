import asyncio
import random
from collections.abc import Callable
from contextlib import asynccontextmanager

from fastapi import FastAPI, HTTPException, Request
from pydantic import BaseModel, Field, field_validator
from pydantic_settings import BaseSettings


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
    latency_ms: int = Field(default=0, ge=0)
    error_rate: float = Field(default=0, ge=0, le=1)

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

    # Simulated slowness and failures, used to test fallback.
    await asyncio.sleep(settings.latency_ms / 1000)
    if random.random() < settings.error_rate:
        raise HTTPException(status_code=503, detail="Simulated failure")

    return RankResponse(model_version=model_id, items=MODELS[model_id](body.items))


@app.get("/healthz")
async def healthz() -> HealthResponse:
    return HealthResponse(status="ok")
