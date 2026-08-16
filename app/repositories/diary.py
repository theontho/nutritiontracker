import json
import sqlite3
from datetime import UTC, datetime


def _storage_timestamp(value: datetime) -> str:
    if value.utcoffset() is None:
        raise ValueError("diary timestamps must include a UTC offset")
    return (
        value.astimezone(UTC)
        .replace(tzinfo=None)
        .isoformat(sep=" ", timespec="seconds")
    )


class DiaryRepository:
    def __init__(self, conn: sqlite3.Connection):
        self.conn = conn

    _SELECT = """
        SELECT d.*, f.is_private AS food_is_private
        FROM diary_entries d
        JOIN foods f ON f.id = d.food_id
    """

    def create(
        self,
        *,
        user_id: int,
        date: str,
        meal_type: str,
        food_id: int,
        food_snapshot: dict,
        food_name: str = "",  # populated from food_snapshot["name"] by the route layer; defaults to "" for backward compat
        amount: float,
        unit: str,
        grams: float,
        nutrients_total: dict,
        amount_method: str = "unspecified",
        custom_quantity: float | None = None,
        custom_unit_name: str | None = None,
        created_at: datetime | None = None,
    ) -> int:
        cur = self.conn.execute(
            """INSERT INTO diary_entries
               (user_id, date, meal_type, food_id, food_snapshot, food_name,
                amount, unit, grams, amount_method, custom_quantity,
                custom_unit_name, nutrients_total, created_at)
               VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
                       COALESCE(?, datetime('now')))""",
            (
                user_id,
                date,
                meal_type,
                food_id,
                json.dumps(food_snapshot),
                food_name,
                amount,
                unit,
                grams,
                amount_method,
                custom_quantity,
                custom_unit_name,
                json.dumps(nutrients_total),
                _storage_timestamp(created_at) if created_at else None,
            ),
        )
        self.conn.commit()
        if cur.lastrowid is None:
            raise RuntimeError("SQLite did not return a diary entry ID")
        return cur.lastrowid

    def get(self, entry_id: int) -> dict | None:
        row = self.conn.execute(
            f"{self._SELECT} WHERE d.id = ?", (entry_id,)
        ).fetchone()
        if not row:
            return None
        d = dict(row)
        d["food_snapshot"] = json.loads(d["food_snapshot"])
        d["nutrients_total"] = json.loads(d["nutrients_total"])
        return d

    def list_by_date(self, *, user_id: int, date: str) -> list[dict]:
        rows = self.conn.execute(
            f"{self._SELECT} WHERE d.user_id = ? AND d.date = ? ORDER BY d.created_at",
            (user_id, date),
        ).fetchall()
        results = []
        for row in rows:
            d = dict(row)
            d["food_snapshot"] = json.loads(d["food_snapshot"])
            d["nutrients_total"] = json.loads(d["nutrients_total"])
            results.append(d)
        return results

    def search_by_food_name(self, *, user_id: int, query: str) -> list[dict]:
        """Return all diary entries whose food_name contains the query string (case-insensitive), newest first.

        Note: uses a leading-wildcard LIKE ('%term%') which bypasses the idx_diary_food_name index.
        This is a full table scan on diary_entries — acceptable for single-user personal-scale data.
        """
        rows = self.conn.execute(
            f"""{self._SELECT}
               WHERE d.user_id = ?
                 AND LOWER(d.food_name) LIKE '%' || LOWER(?) || '%'
               ORDER BY d.date DESC, d.created_at DESC""",
            (user_id, query),
        ).fetchall()
        results = []
        for row in rows:
            d = dict(row)
            d["food_snapshot"] = json.loads(d["food_snapshot"])
            d["nutrients_total"] = json.loads(d["nutrients_total"])
            results.append(d)
        return results

    def update(self, entry_id: int, **kwargs) -> bool:
        if not kwargs:
            return False
        if "created_at" in kwargs:
            kwargs["created_at"] = _storage_timestamp(kwargs["created_at"])
        for k in ("food_snapshot", "nutrients_total"):
            if k in kwargs and isinstance(kwargs[k], dict):
                kwargs[k] = json.dumps(kwargs[k])
        sets = ", ".join(f"{k} = ?" for k in kwargs)
        values = list(kwargs.values()) + [entry_id]
        self.conn.execute(
            f"UPDATE diary_entries SET {sets}, updated_at = datetime('now') WHERE id = ?",
            values,
        )
        self.conn.commit()
        return True

    def delete(self, entry_id: int) -> bool:
        cur = self.conn.execute("DELETE FROM diary_entries WHERE id = ?", (entry_id,))
        self.conn.commit()
        return cur.rowcount > 0
