import pytest


def rule(percent):
    return {
        "baseline": "v1",
        "candidate": "v2",
        "experiment": "ranking-01",
        "candidate_percent": percent,
    }


def test_each_change_adds_a_revision(client, read_revisions):
    first = client.put("/routes/recommendations", json=rule(20))
    second = client.put("/routes/recommendations", json=rule(50))

    assert first.json() == {"objective": "recommendations", "revision": 1}
    assert second.json() == {"objective": "recommendations", "revision": 2}
    assert read_revisions("recommendations") == [(1, "v2", 20), (2, "v2", 50)]


def test_each_objective_has_its_own_revisions(client):
    client.put("/routes/recommendations", json=rule(20))

    response = client.put("/routes/search", json={"baseline": "v1"})

    assert response.json() == {"objective": "search", "revision": 1}


@pytest.mark.parametrize(
    "body",
    [
        {"baseline": "v99"},
        {**rule(20), "candidate": "v99"},
        {**rule(20), "candidate": "v1"},
        {**rule(20), "experiment": None},
        rule(101),
    ],
    ids=[
        "unknown baseline",
        "unknown candidate",
        "candidate is baseline",
        "no experiment",
        "percent over 100",
    ],
)
def test_bad_rule_is_rejected_and_not_saved(client, read_revisions, body):
    assert client.put("/routes/recommendations", json=body).status_code == 422
    assert read_revisions("recommendations") == []


def test_model_needs_an_existing_shard(client):
    response = client.put("/models/v3", json={"routing_key": "shard-z"})

    assert response.status_code == 422
