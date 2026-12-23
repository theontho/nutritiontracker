package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var relativeDates = map[string]int{
	"today":     0,
	"yesterday": -1,
	"tomorrow":  1,
}

var (
	agoPattern           = regexp.MustCompile(`^(?P<count>\d+)\s*(?P<unit>s|sec(?:ond)?s?|m|min(?:ute)?s?|h|hr|hours?|d|days?)\s+ago$`)
	namedDateTimePattern = regexp.MustCompile(`^(?P<day>today|yesterday|tomorrow)(?:\s+at)?\s+(?P<clock>\d{1,2}:\d{2}(?::\d{2})?)$`)
)

// nowFunc can be overridden in tests for deterministic local date/time behavior.
var nowFunc = time.Now

// LocalNow returns the current local time with its UTC offset.
func LocalNow() time.Time {
	return nowFunc()
}

// LocalToday returns the current local calendar date at midnight in the local timezone.
func LocalToday() time.Time {
	now := LocalNow()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// FormatISODate formats a time.Time as YYYY-MM-DD.
func FormatISODate(d time.Time) string {
	return d.Format("2006-01-02")
}

// FormatLocalRFC3339 formats a time.Time as YYYY-MM-DDTHH:MM:SS±HH:MM matching Python isoformat(timespec="seconds").
func FormatLocalRFC3339(t time.Time) string {
	return t.Format("2006-01-02T15:04:05-07:00")
}

// FormatLocalClock formats a time.Time's clock component as HH:MM:SS.
func FormatLocalClock(t time.Time) string {
	return t.Format("15:04:05")
}

// ParseLocalDate parses YYYY-MM-DD, today, yesterday, or tomorrow relative to today (or LocalToday when nil).
func ParseLocalDate(value string, today *time.Time) (time.Time, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	var current time.Time
	if today != nil {
		current = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	} else {
		current = LocalToday()
	}

	if offset, ok := relativeDates[normalized]; ok {
		return current.AddDate(0, 0, offset), nil
	}

	if len(normalized) == 10 {
		if parsed, err := time.ParseInLocation("2006-01-02", normalized, current.Location()); err == nil {
			return parsed, nil
		}
	}

	return time.Time{}, fmt.Errorf("%q must be YYYY-MM-DD, today, yesterday, or tomorrow", value)
}

func parseClock(value string) (hour, minute, second int, err error) {
	trimmed := strings.TrimSpace(value)
	// Strip optional fractional seconds.
	if dot := strings.IndexByte(trimmed, '.'); dot != -1 {
		frac := trimmed[dot+1:]
		if frac == "" {
			return 0, 0, 0, fmt.Errorf("%q must contain a time as HH:MM or HH:MM:SS", value)
		}
		for i := range len(frac) {
			if frac[i] < '0' || frac[i] > '9' {
				return 0, 0, 0, fmt.Errorf("%q must contain a time as HH:MM or HH:MM:SS", value)
			}
		}
		trimmed = trimmed[:dot]
	}

	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("%q must contain a time as HH:MM or HH:MM:SS", value)
	}
	if len(parts[0]) < 1 || len(parts[0]) > 2 || len(parts[1]) != 2 || (len(parts) == 3 && len(parts[2]) != 2) {
		return 0, 0, 0, fmt.Errorf("%q must contain a time as HH:MM or HH:MM:SS", value)
	}

	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	s := 0
	var err3 error
	if len(parts) == 3 {
		s, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || h < 0 || h > 23 || m < 0 || m > 59 || s < 0 || s > 59 {
		return 0, 0, 0, fmt.Errorf("%q must contain a time as HH:MM or HH:MM:SS", value)
	}
	return h, m, s, nil
}

// ParseLocalMoment parses human-facing local timestamps: now, right now, today/yesterday/tomorrow,
// relative offsets ('30m ago', '2 hours ago'), named date + clock ('yesterday at 20:00'),
// ISO datetimes (with or without timezone), or local clock times ('14:30').
func ParseLocalMoment(value string, now *time.Time) (time.Time, error) {
	var base time.Time
	if now != nil {
		base = *now
	} else {
		base = LocalNow()
	}
	current := time.Date(
		base.Year(), base.Month(), base.Day(),
		base.Hour(), base.Minute(), base.Second(),
		0, base.Location(),
	)

	normalized := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")

	if normalized == "now" || normalized == "right now" {
		return current, nil
	}
	if offset, ok := relativeDates[normalized]; ok {
		return current.AddDate(0, 0, offset), nil
	}

	if m := agoPattern.FindStringSubmatch(normalized); m != nil {
		count, err := strconv.Atoi(m[1])
		if err != nil {
			return time.Time{}, fmt.Errorf("%q must be now, a relative time such as '30m ago', a local time, or an ISO date and time", value)
		}
		unit := m[2]
		var delta time.Duration
		switch {
		case strings.HasPrefix(unit, "s"):
			delta = time.Duration(count) * time.Second
		case strings.HasPrefix(unit, "m"):
			delta = time.Duration(count) * time.Minute
		case strings.HasPrefix(unit, "h"):
			delta = time.Duration(count) * time.Hour
		default:
			delta = time.Duration(count) * 24 * time.Hour
		}
		return current.Add(-delta), nil
	}

	if m := namedDateTimePattern.FindStringSubmatch(normalized); m != nil {
		day, err := ParseLocalDate(m[1], &current)
		if err != nil {
			return time.Time{}, err
		}
		h, min, s, err := parseClock(m[2])
		if err != nil {
			return time.Time{}, err
		}
		return time.Date(day.Year(), day.Month(), day.Day(), h, min, s, 0, current.Location()), nil
	}

	if parsed, ok := parseISODateTime(strings.TrimSpace(value), current.Location()); ok {
		inLoc := parsed.In(current.Location())
		return time.Date(
			inLoc.Year(), inLoc.Month(), inLoc.Day(),
			inLoc.Hour(), inLoc.Minute(), inLoc.Second(),
			0, current.Location(),
		), nil
	}

	if h, min, s, err := parseClock(normalized); err == nil {
		return time.Date(current.Year(), current.Month(), current.Day(), h, min, s, 0, current.Location()), nil
	}

	return time.Time{}, fmt.Errorf(
		"%q must be now, a relative time such as '30m ago', a local time, or an ISO date and time",
		value,
	)
}

func parseISODateTime(raw string, loc *time.Location) (time.Time, bool) {
	// Normalize lowercase 't' and 'z' so case-insensitive ISO inputs parse cleanly.
	upper := strings.ToUpper(raw)

	// Layouts with explicit timezone offsets first.
	tzLayouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04Z07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04Z07:00",
	}
	for _, layout := range tzLayouts {
		if t, err := time.Parse(layout, upper); err == nil {
			return t, true
		}
	}

	// Naive local datetime layouts.
	localLayouts := []string{
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range localLayouts {
		if t, err := time.ParseInLocation(layout, upper, loc); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}
