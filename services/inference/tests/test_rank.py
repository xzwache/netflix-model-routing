import pytest
from fastapi.testclient import TestClient
from inference import main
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


def test_rank_requires_items(client):
    response = client.post("/rank", json={"objective_config": {"model_id": "v1"}})

    assert response.status_code == 422


def test_model_crash_returns_500_and_is_counted(monkeypatch):
    def crash(items):
        raise RuntimeError("model crashed")

    monkeypatch.setenv("MODEL_IDS", '["v1"]')
    monkeypatch.setitem(main.MODELS, "v1", crash)

    with TestClient(app, raise_server_exceptions=False) as client:
        assert rank(client, "v1").status_code == 500
        metrics = client.get("/metrics").text

    assert 'inference_requests_total{model="v1",status="error"}' in metrics


def test_metrics_count_requests_by_model(client):
    rank(client, "v2")

    metrics = client.get("/metrics").text

    assert 'inference_requests_total{model="v2",status="ok"}' in metrics
    assert 'inference_latency_seconds_count{model="v2"}' in metrics
