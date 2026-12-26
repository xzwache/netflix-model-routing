import asyncio

import httpx2
import pytest

from serving_client import ServingClient, ServingError, ServingTimeout
from prometheus_client import REGISTRY

V1 = {"routing_key": "shard-a", "objective_config": {"model_id": "v1"}}
V2 = {"routing_key": "shard-b", "objective_config": {"model_id": "v2"}}
V2_WITH_FALLBACK = {**V2, "fallback": V1}

ITEMS = [7, 3, 9]
REVERSED = [9, 3, 7]


class FakePlatform:
    """Stands in for Lightbulb and Envoy. Change the fields to break things."""

    def __init__(self, decision):
        self.decision = decision
        self.lightbulb_status = 200
        self.shard_status = {"shard-a": 200, "shard-b": 200}
        self.shard_delay = {"shard-a": 0, "shard-b": 0}
        self.unreachable = set()
        self.calls = []
        self.request_ids = []

    async def handle(self, request):
        self.request_ids.append(request.headers["x-request-id"])
        if request.url.host == "lightbulb":
            return httpx2.Response(self.lightbulb_status, json=self.decision)

        shard = request.headers["x-routing-key"]
        self.calls.append(shard)
        await asyncio.sleep(self.shard_delay[shard])
        if shard in self.unreachable:
            raise httpx2.ConnectError("connection refused", request=request)
        items = ITEMS if shard == "shard-a" else REVERSED
        return httpx2.Response(self.shard_status[shard], json={"items": items})


def run(platform, scenario):
    async def main():
        transport = httpx2.MockTransport(platform.handle)
        async with httpx2.AsyncClient(transport=transport) as http:
            return await scenario(
                ServingClient("http://lightbulb", "http://envoy", http)
            )

    return asyncio.run(main())


async def rank(client):
    return await client.rank("recommendations", "42", ITEMS)


def test_healthy_candidate_is_used():
    platform = FakePlatform(V2_WITH_FALLBACK)

    assert run(platform, rank) == REVERSED
    assert platform.calls == ["shard-b"]


@pytest.mark.parametrize("status", [404, 500, 503])
def test_candidate_error_falls_back(status):
    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.shard_status["shard-b"] = status

    assert run(platform, rank) == ITEMS
    assert platform.calls == ["shard-b", "shard-a"]


def test_slow_candidate_falls_back():
    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.shard_delay["shard-b"] = 5

    assert run(platform, rank) == ITEMS


def test_unreachable_candidate_falls_back():
    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.unreachable.add("shard-b")

    assert run(platform, rank) == ITEMS


def test_invalid_request_does_not_fall_back():
    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.shard_status["shard-b"] = 422

    with pytest.raises(ServingError):
        run(platform, rank)
    assert platform.calls == ["shard-b"]


def test_baseline_failure_is_an_error():
    platform = FakePlatform(V1)
    platform.shard_status["shard-a"] = 503

    with pytest.raises(ServingError):
        run(platform, rank)
    assert platform.calls == ["shard-a"]


def test_slow_baseline_times_out():
    platform = FakePlatform(V1)
    platform.shard_delay["shard-a"] = 5

    with pytest.raises(ServingTimeout):
        run(platform, rank)


def test_cached_decision_is_used_when_lightbulb_is_down():
    platform = FakePlatform(V1)

    async def scenario(client):
        await rank(client)
        platform.lightbulb_status = 503
        return await rank(client)

    assert run(platform, scenario) == ITEMS


def test_lightbulb_down_without_cache_is_an_error():
    platform = FakePlatform(V1)
    platform.lightbulb_status = 503

    with pytest.raises(ServingError):
        run(platform, rank)


def test_fallback_is_counted():
    def count():
        labels = {"model": "v2", "reason": "HTTPStatusError"}
        return REGISTRY.get_sample_value("serving_client_fallbacks_total", labels) or 0

    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.shard_status["shard-b"] = 503
    before = count()

    run(platform, rank)

    assert count() == before + 1


def test_same_request_id_is_sent_everywhere_and_logged(caplog):
    platform = FakePlatform(V2_WITH_FALLBACK)
    platform.shard_status["shard-b"] = 503

    run(platform, rank)

    assert len(platform.request_ids) == 3  # Lightbulb, v2, v1
    assert len(set(platform.request_ids)) == 1
    assert platform.request_ids[0] in caplog.text


def test_each_request_gets_its_own_id():
    platform = FakePlatform(V1)

    async def scenario(client):
        await rank(client)
        await rank(client)

    run(platform, scenario)

    assert len(set(platform.request_ids)) == 2
