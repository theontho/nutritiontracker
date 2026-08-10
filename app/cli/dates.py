"""Local date and time parsing for human-facing CLI commands."""

from __future__ import annotations

import re
from datetime import date, datetime, time, timedelta

import click

_RELATIVE_DATES = {
    "today": 0,
    "yesterday": -1,
    "tomorrow": 1,
}
_AGO_PATTERN = re.compile(
    r"^(?P<count>\d+)\s*"
    r"(?P<unit>s|sec(?:ond)?s?|m|min(?:ute)?s?|h|hr|hours?|d|days?)\s+ago$"
)
_NAMED_DATE_TIME_PATTERN = re.compile(
    r"^(?P<day>today|yesterday|tomorrow)(?:\s+at)?\s+"
    r"(?P<clock>\d{1,2}:\d{2}(?::\d{2})?)$"
)


def local_now() -> datetime:
    """Return the current local time with its UTC offset."""
    return datetime.now().astimezone()


def local_today() -> date:
    return local_now().date()


def parse_local_date(value: str, *, today: date | None = None) -> date:
    normalized = value.strip().casefold()
    current = today or local_today()
    if normalized in _RELATIVE_DATES:
        return current + timedelta(days=_RELATIVE_DATES[normalized])
    try:
        return date.fromisoformat(normalized)
    except ValueError:
        raise ValueError(
            f"{value!r} must be YYYY-MM-DD, today, yesterday, or tomorrow"
        ) from None


def _parse_clock(value: str) -> time:
    try:
        parsed = time.fromisoformat(value)
    except ValueError:
        raise ValueError(
            f"{value!r} must contain a time as HH:MM or HH:MM:SS"
        ) from None
    return parsed.replace(microsecond=0)


def parse_local_moment(value: str, *, now: datetime | None = None) -> datetime:
    current = (now or local_now()).replace(microsecond=0)
    normalized = " ".join(value.strip().casefold().split())

    if normalized in {"now", "right now"}:
        return current
    if normalized in _RELATIVE_DATES:
        return current + timedelta(days=_RELATIVE_DATES[normalized])

    ago_match = _AGO_PATTERN.fullmatch(normalized)
    if ago_match:
        count = int(ago_match.group("count"))
        unit = ago_match.group("unit")
        if unit.startswith("s"):
            delta = timedelta(seconds=count)
        elif unit.startswith("m"):
            delta = timedelta(minutes=count)
        elif unit.startswith("h"):
            delta = timedelta(hours=count)
        else:
            delta = timedelta(days=count)
        return current - delta

    named_match = _NAMED_DATE_TIME_PATTERN.fullmatch(normalized)
    if named_match:
        day = parse_local_date(named_match.group("day"), today=current.date())
        return datetime.combine(
            day,
            _parse_clock(named_match.group("clock")),
            tzinfo=current.tzinfo,
        )

    try:
        parsed_datetime = datetime.fromisoformat(normalized)
    except ValueError:
        parsed_datetime = None
    if parsed_datetime is not None:
        if parsed_datetime.tzinfo is None:
            parsed_datetime = parsed_datetime.replace(tzinfo=current.tzinfo)
        return parsed_datetime.astimezone(current.tzinfo).replace(microsecond=0)

    try:
        parsed_time = _parse_clock(normalized)
    except ValueError:
        pass
    else:
        return datetime.combine(current.date(), parsed_time, tzinfo=current.tzinfo)

    raise ValueError(
        f"{value!r} must be now, a relative time such as '30m ago', "
        "a local time, or an ISO date and time"
    )


class LocalDate(click.ParamType):
    name = "date"

    def convert(self, value, param, ctx):
        if isinstance(value, datetime):
            return value.date()
        if isinstance(value, date):
            return value
        try:
            return parse_local_date(value)
        except (AttributeError, TypeError, ValueError) as exc:
            self.fail(str(exc), param, ctx)


class LocalMoment(click.ParamType):
    name = "when"

    def convert(self, value, param, ctx):
        if isinstance(value, datetime):
            if value.tzinfo is None:
                return value.replace(tzinfo=local_now().tzinfo)
            return value
        try:
            return parse_local_moment(value)
        except (AttributeError, TypeError, ValueError) as exc:
            self.fail(str(exc), param, ctx)


LOCAL_DATE = LocalDate()
LOCAL_MOMENT = LocalMoment()
