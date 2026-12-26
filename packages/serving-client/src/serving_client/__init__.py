import asyncio
import logging
from collections import OrderedDict
from typing import Any
from serving_client.metrics import FALLBACKS
from uuid import uuid4

import httpx2

logger = logging.getLogger(__name__)

Decision = dict[str, Any]


class ServingError(Exception):
    """The platform could not return an answer."""


class ServingTimeout(ServingError):
    """The platform did not answer in time."""


class ServingClient:
    def __init__(
        self,
        lightbulb_url: str,
        envoy_url: str,
        http: httpx2.AsyncClient,
        *,
        total_timeout: float = 0.3,
        lightbulb_timeout: float = 0.1,
        candidate_timeout: float = 0.15,
        cache_size: int = 10_000,
    ):
        self.lightbulb_url = lightbulb_url
        self.envoy_url = envoy_url
        self.http = http
        self.total_timeout = total_timeout
        self.lightbulb_timeout = lightbulb_timeout
        self.candidate_timeout = candidate_timeout
        self.cache_size = cache_size
        self._decisions: OrderedDict[tuple[str, str], Decision] = OrderedDict()

    async def rank(self, objective: str, user_id: str, items: list[int]) -> list[int]:
        request_id = str(uuid4())
        try:
            async with asyncio.timeout(self.total_timeout):
                decision = await self._get_model(request_id, objective, user_id)
                return await self._rank_with_fallback(request_id, decision, items)
        except TimeoutError as error:
            raise ServingTimeout("no answer in time") from error
        except httpx2.HTTPError as error:
            raise ServingError(str(error)) from error

    async def _get_model(self, request_id: str, objective: str, user_id: str) -> Decision:
        """Ask Lightbulb. If it is down, reuse its last answer for this user."""
        key = (objective, user_id)
        try:
            async with asyncio.timeout(self.lightbulb_timeout):
                decision = await self._resolve(request_id, objective, user_id)
        except (TimeoutError, httpx2.HTTPError) as error:
            if key not in self._decisions or not _is_outage(error):
                raise
            logger.warning(
                "request_id=%s Lightbulb is unavailable, using the cached decision",
                request_id,
            )
            return self._decisions[key]

        self._decisions[key] = decision
        self._decisions.move_to_end(key)
        if len(self._decisions) > self.cache_size:
            self._decisions.popitem(last=False)
        return decision

    async def _rank_with_fallback(
        self, request_id: str, decision: Decision, items: list[int]
    ) -> list[int]:
        fallback = decision.get("fallback")
        if fallback is None:
            return await self._get_rank(request_id, decision, items)

        try:
            async with asyncio.timeout(self.candidate_timeout):
                return await self._get_rank(request_id, decision, items)
        except (TimeoutError, httpx2.HTTPError) as error:
            if not (_is_outage(error) or _is_not_found(error)):
                raise
            model_id = decision["objective_config"]["model_id"]
            reason = type(error).__name__
            logger.warning(
                "request_id=%s Model %s failed (%s), falling back to %s",
                request_id,
                model_id,
                reason,
                fallback["objective_config"]["model_id"],
            )
            FALLBACKS.labels(model=model_id, reason=reason).inc()
        return await self._get_rank(request_id, fallback, items)

    async def _resolve(self, request_id: str, objective: str, user_id: str) -> Decision:
        headers = {"x-request-id": request_id}
        response = await self.http.post(
            f"{self.lightbulb_url}/resolve",
            json={"objective": objective, "user_id": user_id},
            headers=headers,
        )
        response.raise_for_status()
        return response.json()

    async def _get_rank(self, request_id: str, decision: Decision, items: list[int]) -> list[int]:
        headers = {"x-request-id": request_id, "x-routing-key": decision["routing_key"]}
        response = await self.http.post(
            f"{self.envoy_url}/rank",
            headers=headers,
            json={"objective_config": decision["objective_config"], "items": items},
        )
        response.raise_for_status()
        return response.json()["items"]


def _is_outage(error: Exception) -> bool:
    """Timeouts, connection errors and 5xx. Not 4xx: the request itself is wrong."""
    if isinstance(error, httpx2.HTTPStatusError):
        return error.response.status_code >= 500
    return True


def _is_not_found(error: Exception) -> bool:
    """Envoy does not know the shard, or the shard does not host the model."""
    return (
        isinstance(error, httpx2.HTTPStatusError) and error.response.status_code == 404
    )
