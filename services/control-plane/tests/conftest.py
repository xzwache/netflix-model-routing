import os
from pathlib import Path

import pytest
from alembic import command
from alembic.config import Config
from fastapi.testclient import TestClient
from sqlalchemy import create_engine, make_url, text

from control_plane.main import app

TEST_DATABASE = "control_plane_test"
ALEMBIC_INI = Path(__file__).parent.parent / "alembic.ini"


@pytest.fixture(scope="session")
def database_url():
    """A fresh database, built by the real migrations. Your data is not touched."""
    url = make_url(os.environ["DATABASE_URL"])
    admin = create_engine(url, isolation_level="AUTOCOMMIT")
    with admin.connect() as connection:
        connection.execute(text(f"DROP DATABASE IF EXISTS {TEST_DATABASE} WITH (FORCE)"))
        connection.execute(text(f"CREATE DATABASE {TEST_DATABASE}"))
    admin.dispose()

    test_url = url.set(database=TEST_DATABASE).render_as_string(hide_password=False)
    with pytest.MonkeyPatch.context() as monkeypatch:
        monkeypatch.setenv("DATABASE_URL", test_url)
        command.upgrade(Config(ALEMBIC_INI), "head")
        yield test_url


@pytest.fixture
def client(database_url):
    """The API with two shards and two models, and no routes."""
    engine = create_engine(database_url)
    with engine.begin() as connection:
        connection.execute(text("TRUNCATE route_revisions, models, shards"))
    engine.dispose()

    with TestClient(app) as test_client:
        for shard, host in (("shard-a", "inference-a"), ("shard-b", "inference-b")):
            response = test_client.put(
                f"/shards/{shard}", json={"host": host, "port": 8001}
            )
            assert response.status_code == 200
        for model, shard in (("v1", "shard-a"), ("v2", "shard-b")):
            response = test_client.put(f"/models/{model}", json={"routing_key": shard})
            assert response.status_code == 200
        yield test_client


@pytest.fixture
def read_revisions(database_url):
    """Read (revision, candidate, candidate_percent) rows straight from the database."""

    def read(objective):
        engine = create_engine(database_url)
        with engine.connect() as connection:
            rows = connection.execute(
                text(
                    "SELECT revision, candidate, candidate_percent FROM route_revisions"
                    " WHERE objective = :objective ORDER BY revision"
                ),
                {"objective": objective},
            ).all()
        engine.dispose()
        return [tuple(row) for row in rows]

    return read
