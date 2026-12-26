from prometheus_client import Counter

FALLBACKS = Counter("serving_client_fallbacks_total", "Client fallbacks to default model total", ["model", "reason"])
