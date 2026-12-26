# Model Serving Routing

**Ship a new ranking model to 20% of users, survive its failure, and keep the routing layer out of the way of the data.**

Applications shouldn't need to know which model version is live, where it runs, or what to do when it breaks. In this project a backend asks for an *objective*, such as `recommendations`. The platform picks the model for that user, routes the request to the servers that host it, and falls back to the proven model if the new one fails.

The design is inspired by Netflix's article [State of Routing in Model Serving](https://netflixtechblog.com/state-of-routing-in-model-serving-16e22fe18741), which describes a decision service called Lightbulb working alongside Envoy.

> This is an independent learning project, not affiliated with or endorsed by Netflix. The article describes the architecture; the API schemas, traffic-split algorithm, fallback rules and client library here are my own decisions. The ranking models are simple stand-ins: v1 keeps the order of the items and v2 reverses it, which makes routing easy to observe.

**Status:** the request path works end to end. The control plane is in progress. See the [roadmap](#roadmap).

## Architecture

```mermaid
flowchart LR
    subgraph backend["Backend service"]
        client["Serving client<br/>deadlines, cache, fallback"]
    end

    client -->|"1. objective + user ID"| lightbulb["Lightbulb<br/>picks the model"]
    lightbulb -->|"2. routing key + model + fallback"| client
    client -->|"3. items + x-routing-key header"| envoy["Envoy<br/>picks the shard"]
    envoy -->|shard-a| a["Inference A<br/>model v1"]
    envoy -->|shard-b| b["Inference B<br/>model v2"]

    file["routes.local.json"] -->|"read at startup"| lightbulb

    operator["Operator"] -.->|"planned"| control["Control plane API<br/>(in progress)"]
    control -.-> db[("PostgreSQL<br/>rule revisions")]
    control -.->|"planned: config snapshots"| lightbulb
    control -.->|"planned: REST xDS"| envoy

    classDef planned stroke-dasharray: 5 5
    class operator,control,db planned
```

Solid lines work today. Dashed lines are in progress or planned.

### How one request flows

1. The backend calls `rank("recommendations", user_id, items)` on the client library.
2. The client asks **Lightbulb** which model this user gets. Lightbulb returns a routing key, the model ID and, for users on the new model, a fallback.
3. The client sends the items to **Envoy** with an `x-routing-key` header. Envoy maps the key to a shard without parsing the body.
4. The **inference shard** runs the model and returns the ranked items.
5. If the new model fails, the client calls the fallback once, within the same overall deadline.

### Terms

| Term | Meaning |
|---|---|
| Objective | What the caller wants, for example `recommendations` |
| Baseline / candidate | The proven model / the new model receiving part of the traffic |
| Shard | A group of inference servers hosting one or more models |
| Routing key | The name of the shard a request should reach |

## Key design decisions

| Decision | Why |
|---|---|
| **The decision service is outside the data path** | Lightbulb sees only an objective and a user ID, never the items. Payloads aren't deserialized and re-serialized by an extra proxy, and a Lightbulb outage doesn't have to stop traffic. |
| **Callers ask for an objective, not a model** | Models can be replaced without changing or redeploying the applications that use them. |
| **The traffic split is a hash, not a random choice** | SHA-256 of `experiment:user_id` gives each user a fixed number from 0 to 99. Users stay in the same group between requests with no stored state, and raising the percentage only adds users to the candidate. |
| **Lightbulb returns the fallback with the decision** | When the candidate fails, the client can switch immediately instead of spending its deadline on a second lookup. |
| **Invalid input doesn't trigger a fallback** | A 422 means the request itself is wrong, so another model would reject it too. |
| **Bad configuration stops Lightbulb from starting** | Unknown models and duplicate objectives are caught at startup, not by a user's request. |
| **Rules are append-only revisions** *(schema ready, API in progress)* | Every change adds a revision. The history is never lost, and a rollback publishes an old rule as a new revision. |

## What happens when things fail

| Failure | Behaviour |
|---|---|
| Candidate times out, returns 5xx, refuses connections or isn't found (404) | One call to the baseline within the remaining deadline |
| Lightbulb is down, and this client has already resolved this user and objective | The cached decision is used |
| Lightbulb is down, nothing cached | `ServingError` |
| Baseline fails | `ServingError` |
| Invalid request (422) | `ServingError`, no fallback |
| Overall deadline exceeded | `ServingTimeout` |

Default deadlines are 300 ms overall, 100 ms for Lightbulb and 150 ms for the candidate. The decision cache is in memory and holds 10,000 entries. All four are constructor arguments of `ServingClient`.

## Quick start

You need Docker with Compose, [uv](https://docs.astral.sh/uv/) and `make`. The Python packages require Python 3.13 or later.

```bash
git clone git@github.com:xzwache/netflix-model-routing.git
cd netflix-model-routing
make up
```

Give the services a few seconds to start, then send requests for 100 users:

```bash
(cd packages/serving-client && uv run python demo.py)
```

Expected output with the included configuration, which sends 20% of traffic to v2:

```
v1: 77  v2: 23  errors: 0
```

It's 23 rather than exactly 20 because users are assigned by hash, and 100 users is a small sample. The result is the same on every run.

`make down` stops everything.

### Break the new model

Envoy can inject failures into `shard-b`, so nothing in the application code pretends to fail. Make every v2 request return a 503:

```bash
curl -X POST "http://localhost:9901/runtime_modify?fault.http.abort.abort_percent=100"
(cd packages/serving-client && uv run python demo.py)
```

The client logs a warning for each of the 23 fallbacks, and every user still gets an answer:

```
v1: 100  v2: 0  errors: 0
```

Restore v2:

```bash
curl -X POST "http://localhost:9901/runtime_modify?fault.http.abort.abort_percent=0"
```

To simulate a slow model instead, use `fault.http.delay.fixed_delay_percent`. It adds one second, well past the candidate's deadline.

### Change the split

Edit `candidate_percent` in `configs/routes.local.json`, then run `docker compose restart lightbulb`. Replacing this step with an API call is the purpose of the control plane.

## Observability

### Follow one request

The client gives each request an ID and sends it to every service as `x-request-id`. Copy an ID from a fallback warning and search for it:

```bash
docker compose logs | grep <request-id>
```

A fallback leaves four entries. Envoy buffers its access log, so its lines can take about 10 seconds to appear. Shortened example:

```
lightbulb    request_id=… objective=recommendations model=v2
envoy        request_id=… shard=shard-b status=503 duration_ms=…
envoy        request_id=… shard=shard-a status=200 duration_ms=…
inference-a  request_id=… model=v1 status=ok
```

User IDs are never logged or used as metric labels.

### Metrics

| Metric | Labels | Question it answers |
|---|---|---|
| `lightbulb_decisions_total` | `objective`, `model` | Is the split what we configured? |
| `inference_requests_total` | `model`, `status` | Is one model failing more than another? |
| `inference_latency_seconds` | `model` | Is one model slower? |
| `serving_client_fallbacks_total` | `model`, `reason` | How often do users miss the model chosen for them, and why? |

Lightbulb and inference expose Prometheus metrics at `/metrics`. Only Lightbulb's port is published to the host:

```bash
curl -s http://localhost:8000/metrics | grep lightbulb_decisions_total
```

The client is a library, so its counter lives in the backend's process, and that backend is responsible for exposing it. Envoy's own metrics are at `http://localhost:9901/stats/prometheus`.

## Tests

```bash
make test
```

This runs the test suites for inference, Lightbulb, the client and the control plane. They cover the split boundaries, configuration validation, every row of the failure table, metrics, request ID propagation and route revisions. The control plane tests need Docker: they run against PostgreSQL, in a separate database that is recreated each time.

## Repository layout

| Path | Contents |
|---|---|
| `services/lightbulb` | Chooses the model for an objective and user |
| `services/inference` | Runs the models |
| `services/control-plane` | Database schema and migrations; API in progress |
| `packages/serving-client` | Python client library and the demo |
| `envoy/` | Routing, access log and fault injection |
| `configs/` | Models and routes read by Lightbulb |

**Stack:** Python 3.13, FastAPI, Pydantic, Envoy, PostgreSQL, SQLAlchemy, Alembic, Prometheus client, Docker Compose, uv and pytest.

## Roadmap

**Done**
- [x] Request path: client library, Lightbulb, Envoy and two inference shards
- [x] Deterministic traffic split between two models
- [x] Deadlines, decision cache and fallback
- [x] Fault injection in Envoy
- [x] Metrics, and request IDs across all services
- [x] Control plane database schema and migrations

**In progress**
- [ ] Control plane API to register shards and models and publish route revisions

**Planned**
- [ ] Rollback to any earlier revision
- [ ] Lightbulb polls for new rules, swaps them in atomically and keeps the last valid snapshot on disk
- [ ] Envoy receives shard changes through REST xDS, so shards can be added without a restart
- [ ] End-to-end tests for a 0% → 20% → 0% rollout without restarts
- [ ] Load tests with k6, with published results

**Later**
- [ ] Real ranking models, compared offline by NDCG@10
- [ ] Shadow traffic and a Grafana dashboard
- [ ] A benchmark against an in-path proxy
- [ ] A Go version of Lightbulb with the same contract
- [ ] gRPC, OpenTelemetry tracing and Kubernetes

## What production would still need

This repository is built to run locally. Beyond the roadmap, a real deployment would need:

- Authentication and authorization, especially for the control plane
- TLS between services
- Managed secrets; the PostgreSQL credentials in `compose.yaml` are for local use only
- Several replicas of Lightbulb, Envoy and each inference shard
- Metrics collection, alerting and automated deployment

## License

[MIT](LICENSE)
