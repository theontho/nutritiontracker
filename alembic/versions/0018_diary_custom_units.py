"""Preserve custom quantities and unit names on diary entries.

Revision ID: 0018
Revises: 0017
Create Date: 2026-08-16
"""

from alembic import op

revision = "0018"
down_revision = "0017"
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.execute(
        "ALTER TABLE diary_entries ADD COLUMN custom_quantity REAL "
        "CHECK(custom_quantity IS NULL OR custom_quantity > 0)"
    )
    op.execute(
        "ALTER TABLE diary_entries ADD COLUMN custom_unit_name TEXT "
        "CHECK(custom_unit_name IS NULL OR "
        "length(trim(custom_unit_name)) BETWEEN 1 AND 64)"
    )
    op.execute("""
        CREATE TRIGGER validate_diary_custom_units_insert
        BEFORE INSERT ON diary_entries
        WHEN (NEW.custom_quantity IS NULL) != (NEW.custom_unit_name IS NULL)
        BEGIN
            SELECT RAISE(
                ABORT,
                'custom_quantity and custom_unit_name must be provided together'
            );
        END
    """)
    op.execute("""
        CREATE TRIGGER validate_diary_custom_units_update
        BEFORE UPDATE OF custom_quantity, custom_unit_name ON diary_entries
        WHEN (NEW.custom_quantity IS NULL) != (NEW.custom_unit_name IS NULL)
        BEGIN
            SELECT RAISE(
                ABORT,
                'custom_quantity and custom_unit_name must be provided together'
            );
        END
    """)


def downgrade() -> None:
    raise NotImplementedError("downgrade not supported for this migration")
