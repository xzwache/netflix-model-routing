from prometheus_client import Counter, Histogram

REQUESTS = Counter("inference_requests_total", "Rank requests", ["model", "status"])
LATENCY = Histogram("inference_latency_seconds", "Time to rank", ["model"])