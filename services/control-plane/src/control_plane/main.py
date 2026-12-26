from collections.abc import Iterator
from contextlib import asynccontextmanager
from typing import Annotated, Self

from fastapi import Depends, FastAPI, HTTPException, Request
from pydantic import BaseModel, Field, model_validator
from sqlalchemy import create_engine, func, select
from sqlalchemy.exc import IntegrityError
from sqlalchemy.orm import Session

from control_plane.config import Settings
from control_plane.tables import Model, RouteRevision, Shard


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.engine = create_engine(Settings().database_url)
    yield
    app.state.engine.dispose()


app = FastAPI(lifespan=lifespan)


def get_session(request: Request) -> Iterator[Session]:
    with Session(request.app.state.engine) as session:
        yield session


SessionDependencies = Annotated[Session, Depends(get_session)]


class ShardBody(BaseModel):
    host: str
    port: int = Field(ge=1, le=65535)


@app.put("/shards/{routing_key}")
def put_shard(routing_key: str, body: ShardBody, session: SessionDependencies) -> ShardBody:
    session.merge(Shard(routing_key=routing_key, host=body.host, port=body.port))
    session.commit()
    return body


class ModelBody(BaseModel):
    routing_key: str


@app.put("/models/{model_id}")
def put_model(model_id: str, body: ModelBody, session: SessionDependencies) -> ModelBody:
    if session.get(Shard, body.routing_key) is None:
        raise HTTPException(status_code=422, detail="Unknown shard")

    session.merge(Model(model_id=model_id, routing_key=body.routing_key))
    session.commit()
    return body


class RouteBody(BaseModel):
    baseline: str
    experiment: str | None = None
    candidate: str | None = None
    candidate_percent: int = Field(default=0, ge=0, le=100)

    @model_validator(mode="after")
    def check_candidate(self) -> Self:
        if self.candidate_percent > 0 and not (self.candidate and self.experiment):
            raise ValueError("candidate_percent needs a candidate and an experiment")
        if self.candidate == self.baseline:
            raise ValueError("candidate and baseline must be different models")
        return self


class RouteResponse(BaseModel):
    objective: str
    revision: int


def save_revision(session: Session, objective: str, rule: RouteBody) -> RouteResponse:
    """Save the rule as the next revision. Older revisions are never changed."""
    latest = session.scalar(
        select(func.max(RouteRevision.revision)).where(
            RouteRevision.objective == objective
        )
    )
    revision = (latest or 0) + 1

    session.add(
        RouteRevision(
            objective=objective,
            revision=revision,
            baseline=rule.baseline,
            candidate=rule.candidate,
            experiment=rule.experiment,
            candidate_percent=rule.candidate_percent,
        )
    )
    try:
        session.commit()
    except IntegrityError as error:
        # Someone else saved the same revision number first.
        raise HTTPException(
            status_code=409, detail="Route was changed at the same time, try again"
        ) from error
    return RouteResponse(objective=objective, revision=revision)


@app.put("/routes/{objective}")
def put_route(
    objective: str, body: RouteBody, session: SessionDependencies
) -> RouteResponse:
    for model_id in (body.baseline, body.candidate):
        if model_id is not None and session.get(Model, model_id) is None:
            raise HTTPException(status_code=422, detail=f"Unknown model '{model_id}'")

    return save_revision(session, objective, body)


class RollbackBody(BaseModel):
    to_revision: int


@app.post("/routes/{objective}/rollback")
def rollback_route(
    objective: str, body: RollbackBody, session: SessionDependencies
) -> RouteResponse:
    old = session.get(RouteRevision, (objective, body.to_revision))
    if old is None:
        raise HTTPException(status_code=422, detail="Unknown revision")

    rule = RouteBody(
        baseline=old.baseline,
        candidate=old.candidate,
        experiment=old.experiment,
        candidate_percent=old.candidate_percent,
    )
    return save_revision(session, objective, rule)
