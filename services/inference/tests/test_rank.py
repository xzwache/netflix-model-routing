from fastapi.testclient import TestClient

from inference.main import app

client = TestClient(app)


def test_rank_keeps_order():
    response = client.post("/rank", json={"items": [7, 3, 9]})

    assert response.status_code == 200
    assert response.json() == {"model_version": "v1", "items": [7, 3, 9]}


def test_rank_requires_items():
    response = client.post("/rank", json={})

    assert response.status_code == 422
