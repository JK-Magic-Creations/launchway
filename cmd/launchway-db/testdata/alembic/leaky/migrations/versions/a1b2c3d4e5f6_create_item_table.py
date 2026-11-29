"""create item table, and say where it is connected (a migration that prints its address)

Revision ID: a1b2c3d4e5f6
Revises:
"""
import os
import sys

from alembic import op
import sqlalchemy as sa

revision = "a1b2c3d4e5f6"
down_revision = None
branch_labels = None
depends_on = None


def upgrade() -> None:
    print("connecting with " + os.environ["DATABASE_URL"], file=sys.stderr)
    op.create_table(
        "shop_item",
        sa.Column("id", sa.Integer, primary_key=True),
        sa.Column("name", sa.Text, nullable=False),
    )
