import pytest
from pydantic import ValidationError

from lightbulb.config import ServingConfig

MODELS = {"v1": {"routing_key": "shard-a"}}


def test_valid_config_is_accepted():
    config = ServingConfig.model_validate(
        {
            "models": MODELS,
            "routes": [{"objective": "recommendations", "baseline": "v1"}],
        }
    )

    assert config.routes[0].baseline == "v1"


def test_unknown_model_is_rejected():
    with pytest.raises(ValidationError, match="unknown model 'v9'"):
        ServingConfig.model_validate(
            {
                "models": MODELS,
                "routes": [{"objective": "recommendations", "baseline": "v9"}],
            }
        )


def test_duplicate_objective_is_rejected():
    route = {"objective": "recommendations", "baseline": "v1"}

    with pytest.raises(ValidationError, match="duplicate route"):
        ServingConfig.model_validate({"models": MODELS, "routes": [route, route]})


@pytest.mark.parametrize(
    "changes",
    [
        {"candidate": "v9"},
        {"candidate": "v1"},
        {"candidate_percent": 101},
        {"candidate_percent": -1},
        {"candidate": None},
        {"experiment": None},
    ],
)
def test_bad_candidate_settings_are_rejected(changes):
    route = {
        "objective": "recommendations",
        "experiment": "ranking-01",
        "baseline": "v1",
        "candidate": "v2",
        "candidate_percent": 20,
    }
    models = {**MODELS, "v2": {"routing_key": "shard-b"}}

    with pytest.raises(ValidationError):
        ServingConfig.model_validate({"models": models, "routes": [route | changes]})
