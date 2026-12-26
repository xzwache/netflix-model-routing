from prometheus_client import Counter

DECISIONS = Counter("lightbulb_decisions_total", "Models chosen", ["objective", "model"])