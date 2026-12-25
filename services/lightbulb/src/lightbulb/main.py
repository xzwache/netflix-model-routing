from contextlib import asynccontextmanager

from fastapi import FastAPI, HTTPException, Request
from pydantic import BaseModel

from lightbulb.config import ServingConfig, Settings
from lightbulb.selection import select_model


@asynccontextmanager
async def lifespan(app: FastAPI):
    settings = Settings()
    config = ServingConfig.model_validate_json(settings.routes_file.read_text())
    app.state.models = config.models
    app.state.routes = {route.objective: route for route in config.routes}
    yield


app = FastAPI(lifespan=lifespan)


class ResolveRequest(BaseModel):
    objective: str
    user_id: str


class ObjectiveConfig(BaseModel):
    model_id: str


class Decision(BaseModel):
    routing_key: str
    objective_config: ObjectiveConfig


class ResolveResponse(Decision):
    fallback: Decision | None = None


@app.post("/resolve", response_model_exclude_none=True)
async def resolve(body: ResolveRequest, request: Request) -> ResolveResponse:
    route = request.app.state.routes.get(body.objective)
    if route is None:
        raise HTTPException(status_code=404, detail="Unknown objective")

    def decide(model_id: str) -> Decision:
        # ServingConfig guarantees at startup that this model exists.
        return Decision(
            routing_key=request.app.state.models[model_id].routing_key,
            objective_config=ObjectiveConfig(model_id=model_id),
        )

    model_id = select_model(route, body.user_id)
    chosen = decide(model_id)
    return ResolveResponse(
        routing_key=chosen.routing_key,
        objective_config=chosen.objective_config,
        fallback=None if model_id == route.baseline else decide(route.baseline),
    )
