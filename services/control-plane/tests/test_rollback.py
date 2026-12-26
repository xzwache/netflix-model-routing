import pytest


@pytest.fixture
def two_revisions(client):
    for percent in (20, 50):
        response = client.put(
            "/routes/recommendations",
            json={
                "baseline": "v1",
                "candidate": "v2",
                "experiment": "ranking-01",
                "candidate_percent": percent,
            },
        )
        assert response.status_code == 200


def test_rollback_copies_the_old_rule_to_a_new_revision(
    client, two_revisions, read_revisions
):
    response = client.post("/routes/recommendations/rollback", json={"to_revision": 1})

    assert response.status_code == 200
    assert response.json() == {"objective": "recommendations", "revision": 3}
    assert read_revisions("recommendations") == [
        (1, "v2", 20),
        (2, "v2", 50),
        (3, "v2", 20),
    ]


def test_rollback_to_unknown_revision_is_rejected(
    client, two_revisions, read_revisions
):
    response = client.post("/routes/recommendations/rollback", json={"to_revision": 99})

    assert response.status_code == 422
    assert len(read_revisions("recommendations")) == 2
