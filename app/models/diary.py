from datetime import UTC, date, datetime
from typing import Literal

from pydantic import BaseModel, Field, field_validator, model_validator

MealType = Literal["breakfast", "lunch", "dinner", "snack"]
AmountMethod = Literal["measured", "estimated", "unspecified"]


class DiaryEntryCreate(BaseModel):
    food_id: int
    amount: float
    unit: str
    meal_type: MealType
    amount_method: AmountMethod = "unspecified"
    custom_quantity: float | None = Field(default=None, gt=0, allow_inf_nan=False)
    custom_unit_name: str | None = Field(default=None, max_length=64)
    eaten_at: datetime | None = None

    @field_validator("custom_unit_name")
    @classmethod
    def custom_unit_name_is_not_blank(cls, value: str | None) -> str | None:
        if value is None:
            return None
        value = value.strip()
        if not value:
            raise ValueError("custom_unit_name must not be blank")
        return value

    @field_validator("eaten_at")
    @classmethod
    def eaten_at_has_offset(cls, value: datetime | None) -> datetime | None:
        if value is not None and value.utcoffset() is None:
            raise ValueError("eaten_at must include a UTC offset")
        return value

    @model_validator(mode="after")
    def custom_unit_is_complete(self) -> "DiaryEntryCreate":
        if (self.custom_quantity is None) != (self.custom_unit_name is None):
            raise ValueError(
                "custom_quantity and custom_unit_name must be provided together"
            )
        return self


class DiaryEntryUpdate(BaseModel):
    date: str | None = None
    amount: float | None = None
    unit: str | None = None
    meal_type: MealType | None = None
    amount_method: AmountMethod | None = None
    custom_quantity: float | None = Field(default=None, gt=0, allow_inf_nan=False)
    custom_unit_name: str | None = Field(default=None, max_length=64)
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

    @field_validator("custom_unit_name")
    @classmethod
    def custom_unit_name_is_not_blank(cls, value: str | None) -> str | None:
        return DiaryEntryCreate.custom_unit_name_is_not_blank(value)

    @model_validator(mode="after")
    def date_matches_eaten_at(self) -> "DiaryEntryUpdate":
        if (
            self.date is not None
            and self.eaten_at is not None
            and self.date != self.eaten_at.date().isoformat()
        ):
            raise ValueError("date must match the local date in eaten_at")
        return self

    @model_validator(mode="after")
    def custom_unit_update_is_complete(self) -> "DiaryEntryUpdate":
        quantity_set = "custom_quantity" in self.model_fields_set
        name_set = "custom_unit_name" in self.model_fields_set
        if quantity_set != name_set:
            raise ValueError(
                "custom_quantity and custom_unit_name must be updated together"
            )
        if quantity_set and (
            (self.custom_quantity is None) != (self.custom_unit_name is None)
        ):
            raise ValueError(
                "custom_quantity and custom_unit_name must both have values or both be null"
            )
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
    custom_quantity: float | None
    custom_unit_name: str | None
    nutrients_total: dict
    created_at: datetime
    updated_at: datetime

    @field_validator("created_at", "updated_at", mode="after")
    @classmethod
    def timestamps_are_utc(cls, value: datetime) -> datetime:
        if value.tzinfo is None:
            return value.replace(tzinfo=UTC)
        return value.astimezone(UTC)
