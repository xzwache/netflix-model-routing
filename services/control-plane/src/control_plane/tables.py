from datetime import datetime

from sqlalchemy import DateTime, ForeignKey, func
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column


class Base(DeclarativeBase):
    pass


class Shard(Base):
    __tablename__ = "shards"

    routing_key: Mapped[str] = mapped_column(primary_key=True)
    host: Mapped[str]
    port: Mapped[int]


class Model(Base):
    __tablename__ = "models"

    model_id: Mapped[str] = mapped_column(primary_key=True)
    routing_key: Mapped[str] = mapped_column(ForeignKey("shards.routing_key"))


class RouteRevision(Base):
    __tablename__ = "route_revisions"

    objective: Mapped[str] = mapped_column(primary_key=True)
    revision: Mapped[int] = mapped_column(primary_key=True)
    baseline: Mapped[str] = mapped_column(ForeignKey("models.model_id"))
    candidate: Mapped[str | None] = mapped_column(ForeignKey("models.model_id"))
    experiment: Mapped[str | None]
    candidate_percent: Mapped[int]
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=True), server_default=func.now()
    )
