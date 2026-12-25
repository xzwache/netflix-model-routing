from fastapi import FastAPI
from pydantic import BaseModel

app = FastAPI()


class RankRequest(BaseModel):
    items: list[int]


class RankResponse(BaseModel):
    model_version: str
    items: list[int]


class HealthResponse(BaseModel):
    status: str


@app.post("/rank")
async def rank(request: RankRequest) -> RankResponse:
    return RankResponse(model_version="v1", items=request.items)


@app.get("/healthz")
async def healthz() -> HealthResponse:
    return HealthResponse(status="ok")
