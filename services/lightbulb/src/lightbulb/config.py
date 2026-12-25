from pathlib import Path
from typing import Self

from pydantic import BaseModel, Field, model_validator
from pydantic_settings import BaseSettings


class Settings(BaseSettings):
    routes_file: Path


class Model(BaseModel):
    routing_key: str


class Route(BaseModel):
    objective: str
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


class ServingConfig(BaseModel):
    models: dict[str, Model]
    routes: list[Route]

    @model_validator(mode="after")
    def check_routes(self) -> Self:
        seen: set[str] = set()
        for route in self.routes:
            if route.objective in seen:
                raise ValueError(f"duplicate route for objective '{route.objective}'")
            seen.add(route.objective)

            for model_id in (route.baseline, route.candidate):
                if model_id is not None and model_id not in self.models:
                    raise ValueError(
                        f"route '{route.objective}' uses unknown model '{model_id}'"
                    )
        return self
