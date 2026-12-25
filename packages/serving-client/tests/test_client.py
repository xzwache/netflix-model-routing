import asyncio
import json

import httpx2

from serving_client import ServingClient


def test_rank_asks_lightbulb_then_calls_envoy():
    requests = []

    def fake_services(request: httpx2.Request) -> httpx2.Response:
        requests.append(request)
        if request.url.host == "lightbulb":
            return httpx2.Response(
                200,
                json={
                    "routing_key": "shard-a",
                    "objective_config": {"model_id": "v1"},
                },
            )
        return httpx2.Response(200, json={"model_version": "v1", "items": [3, 9, 7]})

    async def call_rank() -> list[int]:
        transport = httpx2.MockTransport(fake_services)
        async with httpx2.AsyncClient(transport=transport) as http:
            client = ServingClient("http://lightbulb", "http://envoy", http)
            return await client.rank("recommendations", "228", [7, 3, 9])

    assert asyncio.run(call_rank()) == [3, 9, 7]

    resolve, rank = requests
    assert resolve.url.path == "/resolve"
    assert json.loads(resolve.content) == {
        "objective": "recommendations",
        "user_id": "228",
    }
    assert rank.url.path == "/rank"
    assert rank.headers["x-routing-key"] == "shard-a"
    assert json.loads(rank.content) == {
        "objective_config": {"model_id": "v1"},
        "items": [7, 3, 9],
    }
