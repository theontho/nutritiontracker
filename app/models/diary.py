from datetime import UTC, date, datetime
from typing import Literal

from pydantic import BaseModel, field_validator, model_validator

MealType = Literal["breakfast", "lunch", "dinner", "snack"]
AmountMethod = Literal["measured", "estimated", "unspecified"]


class DiaryEntryCreate(BaseModel):
    food_id: int
    amount: float
    unit: str
    meal_type: MealType
    amount_method: AmountMethod = "unspecified"
    eaten_at: datetime | None = None

    @field_validator("eaten_at")
    @classmethod
    def eaten_at_has_offset(cls, value: datetime | None) -> datetime | None:
        if value is not None and value.utcoffset() is None:
            raise ValueError("eaten_at must include a UTC offset")
        return value


class DiaryEntryUpdate(BaseModel):
    date: str | None = None
    amount: float | None = None
    unit: str | None = None
    meal_type: MealType | None = None
    amount_method: AmountMethod | None = None
    eaten_at: datetime | None = None

    @field_validator("date")
    @classmethod
    def date_is_iso(cls, value: str | None) -> str | None:
        if value is None:
            return None
        try:
            date.fromisoformat(value)
        except ValueError:
            raise ValueError("date must be YYYY-MM-DD") from None
        return value

    @field_validator("eaten_at")
    @classmethod
    def eaten_at_has_offset(cls, value: datetime | None) -> datetime | None:
        return DiaryEntryCreate.eaten_at_has_offset(value)

    @model_validator(mode="after")
    def date_matches_eaten_at(self) -> "DiaryEntryUpdate":
        if (
            self.date is not None
            and self.eaten_at is not None
            and self.date != self.eaten_at.date().isoformat()
        ):
            raise ValueError("date must match the local date in eaten_at")
        return self


class DiaryEntry(BaseModel):
    id: int
    user_id: int
    date: str
    meal_type: MealType
    food_id: int
    food_is_private: bool
    food_snapshot: dict
    food_name: str
    amount: float
    unit: str
    grams: float
    amount_method: AmountMethod
    nutrients_total: dict
    created_at: datetime
    updated_at: datetime

    @field_validator("created_at", "updated_at", mode="after")
    @classmethod
    def timestamps_are_utc(cls, value: datetime) -> datetime:
        if value.tzinfo is None:
            return value.replace(tzinfo=UTC)
        return value.astimezone(UTC)
