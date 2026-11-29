"""add a note column

Revision ID: b2c3d4e5f6a7
Revises: a1b2c3d4e5f6
"""
from alembic import op
import sqlalchemy as sa

revision = "b2c3d4e5f6a7"
down_revision = 'a1b2c3d4e5f6'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.add_column("shop_item", sa.Column("note", sa.Text))
    op.execute("INSERT INTO shop_item (name, note) VALUES ('first', 'added')")
