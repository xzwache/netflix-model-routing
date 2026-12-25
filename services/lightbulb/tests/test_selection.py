import pytest

from lightbulb.config import Route
from lightbulb.selection import select_model

# For experiment "ranking-01", these users hash to exactly 19 and 20.
USER_19 = "20"
USER_20 = "41"


def make_route(percent: int) -> Route:
    return Route(
        objective="recommendations",
        experiment="ranking-01",
        baseline="v1",
        candidate="v2",
        candidate_percent=percent,
    )


@pytest.mark.parametrize("user_id", [USER_19, USER_20, "228"])
def test_zero_percent_always_uses_baseline(user_id):
    assert select_model(make_route(0), user_id) == "v1"


@pytest.mark.parametrize("user_id", [USER_19, USER_20, "228"])
def test_hundred_percent_always_uses_candidate(user_id):
    assert select_model(make_route(100), user_id) == "v2"


def test_boundary_at_twenty_percent():
    assert select_model(make_route(20), USER_19) == "v2"
    assert select_model(make_route(20), USER_20) == "v1"


def test_route_without_candidate_uses_baseline():
    route = Route(objective="recommendations", baseline="v1")

    assert select_model(route, "228") == "v1"
