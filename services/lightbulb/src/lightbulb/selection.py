import hashlib

from lightbulb.config import Route


def select_model(route: Route, user_id: str) -> str:
    """Return the ID of the model this user should get."""
    if route.candidate is None:
        return route.baseline

    # The same user always gets the same number, from 0 to 99.
    text = f"{route.experiment}:{user_id}"
    digest = hashlib.sha256(text.encode()).digest()
    number = int.from_bytes(digest[:8], "big") % 100

    if number < route.candidate_percent:
        return route.candidate
    return route.baseline
