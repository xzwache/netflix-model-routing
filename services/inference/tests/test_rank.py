import pytest
from fastapi.testclient import TestClient

from inference.main import app


@pytest.fixture
def client(monkeypatch):
    monkeypatch.setenv("MODEL_IDS", '["v1", "v2"]')
    with TestClient(app) as test_client:
        yield test_client


def rank(client: TestClient, model_id: str):
    return client.post(
        "/rank",
        json={"objective_config": {"model_id": model_id}, "items": [7, 3, 9]},
    )


def test_v1_keeps_order(client):
    response = rank(client, "v1")

    assert response.status_code == 200
    assert response.json() == {"model_version": "v1", "items": [7, 3, 9]}


def test_v2_reverses_order(client):
    response = rank(client, "v2")

    assert response.status_code == 200
    assert response.json() == {"model_version": "v2", "items": [9, 3, 7]}


def test_model_not_on_this_shard_returns_404(monkeypatch):
    monkeypatch.setenv("MODEL_IDS", '["v1"]')
    with TestClient(app) as client:
        assert rank(client, "v2").status_code == 404


def test_simulated_failure_returns_503(monkeypatch):
    monkeypatch.setenv("MODEL_IDS", '["v1"]')
    monkeypatch.setenv("ERROR_RATE", "1")
    with TestClient(app) as client:
        assert rank(client, "v1").status_code == 503


def test_rank_requires_items(client):
    response = client.post("/rank", json={"objective_config": {"model_id": "v1"}})

    assert response.status_code == 422
