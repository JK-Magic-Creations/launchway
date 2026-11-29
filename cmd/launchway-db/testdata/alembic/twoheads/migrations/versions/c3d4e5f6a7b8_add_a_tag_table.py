"""add a tag table

Revision ID: c3d4e5f6a7b8
Revises: a1b2c3d4e5f6
"""
from alembic import op
import sqlalchemy as sa

revision = "c3d4e5f6a7b8"
down_revision = 'a1b2c3d4e5f6'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table("shop_tag", sa.Column("id", sa.Integer, primary_key=True))
