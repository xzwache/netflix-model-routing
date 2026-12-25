"""Plays the shop's backend: asks for recommendations for 100 users."""

import asyncio
from collections import Counter

import httpx2

from serving_client import ServingClient, ServingError

MOVIES = [7, 3, 9]


async def main():
    results = Counter()
    async with httpx2.AsyncClient() as http:
        serving = ServingClient("http://localhost:8000", "http://localhost:10000", http)
        for user in range(1, 101):
            try:
                ranked = await serving.rank("recommendations", str(user), MOVIES)
            except ServingError:
                results["errors"] += 1
            else:
                # The stand-in v2 reverses the list, so the order reveals the model.
                results["v1" if ranked == MOVIES else "v2"] += 1

    print(f"v1: {results['v1']}  v2: {results['v2']}  errors: {results['errors']}")


asyncio.run(main())
