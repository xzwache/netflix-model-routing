import json

import pytest
from fastapi.testclient import TestClient

from lightbulb.main import app


@pytest.fixture
def client(tmp_path, monkeypatch):
    routes_file = tmp_path / "routes.json"
    routes_file.write_text(
        json.dumps(
            {
                "models": {
                    "v1": {"routing_key": "shard-a"},
                    "v2": {"routing_key": "shard-b"},
                },
                "routes": [
                    {"objective": "recommendations", "baseline": "v1"},
                    {
                        "objective": "new-model-for-everyone",
                        "experiment": "ranking-01",
                        "baseline": "v1",
                        "candidate": "v2",
                        "candidate_percent": 100,
                    },
                ],
            }
        )
    )
    monkeypatch.setenv("ROUTES_FILE", str(routes_file))
    # "with" runs lifespan, which loads the config
    with TestClient(app) as test_client:
        yield test_client


def test_resolve_returns_model_and_routing_key(client):
    response = client.post(
        "/resolve", json={"objective": "recommendations", "user_id": "228"}
    )

    assert response.status_code == 200
    assert response.json() == {
        "routing_key": "shard-a",
        "objective_config": {"model_id": "v1"},
    }


def test_unknown_objective_returns_404(client):
    response = client.post("/resolve", json={"objective": "search", "user_id": "228"})

    assert response.status_code == 404


def test_missing_user_id_returns_422(client):
    response = client.post("/resolve", json={"objective": "recommendations"})

    assert response.status_code == 422


def test_candidate_comes_with_fallback(client):
    response = client.post(
        "/resolve", json={"objective": "new-model-for-everyone", "user_id": "228"}
    )

    assert response.json() == {
        "routing_key": "shard-b",
        "objective_config": {"model_id": "v2"},
        "fallback": {
            "routing_key": "shard-a",
            "objective_config": {"model_id": "v1"},
        },
    }

def test_decisions_are_counted(client):
    client.post("/resolve", json={"objective": "new-model-for-everyone", "user_id": "228"})

    metrics = client.get("/metrics").json()
    expected = 'lightbulb_decisions_total{model="v2",objective="new-model-for-everyone"}'
    assert metrics == expected