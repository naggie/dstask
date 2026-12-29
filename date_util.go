package dstask

import (
	"errors"
	"strings"
	"time"
)

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// Construct midnight on the target date. AddDate would carry a 01:00
// start across days when a DST change skips midnight.
func dayBoundary(t time.Time, offset int) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day+offset, 0, 0, 0, 0, t.Location())
}

// parseDuePeriod maps due:this-week, due:next-week, due:this-month and
// due:next-month to an inclusive date range. Weeks run from Monday to Sunday.
func parseDuePeriod(dueStr string, now time.Time) (start, end time.Time, ok bool) {
	period, found := strings.CutPrefix(dueStr, "due:")
	if !found {
		return start, end, false
	}

	year, month, _ := now.Date()
	sinceMonday := (int(now.Weekday()) + 6) % 7

	switch period {
	case "this-week":
		start = dayBoundary(now, -sinceMonday)
		return start, dayBoundary(start, 6), true
	case "next-week":
		start = dayBoundary(now, 7-sinceMonday)
		return start, dayBoundary(start, 6), true
	case "this-month":
		return time.Date(year, month, 1, 0, 0, 0, 0, time.Local),
			time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local), true
	case "next-month":
		return time.Date(year, month+1, 1, 0, 0, 0, 0, time.Local),
			time.Date(year, month+2, 0, 0, 0, 0, 0, time.Local), true
	}

	return start, end, false
}

func daysIn(year int, month time.Month) int {
	// day 0 of the next month is the last day of this one
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// parseShortDate parses MM-DD and DD dates, taking the missing parts from now.
// Days that the month does not have are rejected rather than rolled over.
func parseShortDate(dateStr string, now time.Time) (time.Time, bool) {
	year, month, _ := now.Date()

	t, err := time.ParseInLocation("01-02", dateStr, time.Local)
	if err == nil && t.Day() <= daysIn(year, t.Month()) {
		return t.AddDate(year, 0, 0), true
	}
	t, err = time.ParseInLocation("2", dateStr, time.Local)
	if err == nil && t.Day() <= daysIn(year, month) {
		return t.AddDate(year, int(month)-1, 0), true
	}

	return time.Time{}, false
}

func weekDayStrToTime(dateStr string, selector string) (due time.Time) {
	weekdays := map[string]time.Weekday{
		"sun":       time.Sunday,
		"sunday":    time.Sunday,
		"mon":       time.Monday,
		"monday":    time.Monday,
		"tue":       time.Tuesday,
		"tues":      time.Tuesday,
		"tuesday":   time.Tuesday,
		"wed":       time.Wednesday,
		"wednesday": time.Wednesday,
		"thu":       time.Thursday,
		"thur":      time.Thursday,
		"thurs":     time.Thursday,
		"thursday":  time.Thursday,
		"fri":       time.Friday,
		"friday":    time.Friday,
		"sat":       time.Saturday,
		"saturday":  time.Saturday,
	}
	nowWeekday := time.Now().Weekday()
	targetWeekday, ok := weekdays[strings.ToLower(dateStr)]
	if !ok {
		return time.Time{}
	}
	daysDifference := int(targetWeekday) - int(nowWeekday)

	if selector == "next" {
		return startOfDay(time.Now().AddDate(0, 0, daysDifference+7))
	}
	if selector == "this" || selector == "" {
		if daysDifference < 0 {
			return startOfDay(time.Now().AddDate(0, 0, daysDifference+7))
		}
	}
	return startOfDay(time.Now().AddDate(0, 0, daysDifference))
}

func ParseStrToDate(dateStr string) (time.Time, error) {
	now := time.Now()
	lower := strings.ToLower(strings.TrimSpace(dateStr))

	switch lower {
	case "today":
		return startOfDay(now), nil
	case "tomorrow":
		return startOfDay(now.AddDate(0, 0, 1)), nil
	case "yesterday":
		return startOfDay(now.AddDate(0, 0, -1)), nil
	}

	// Check for next-[weekday], this-[weekday]
	parts := strings.SplitN(lower, "-", 2)
	if len(parts) == 2 {
		selector, rest := parts[0], parts[1]
		if wdTime := weekDayStrToTime(rest, selector); !wdTime.IsZero() {
			if selector != "this" && selector != "next" {
				return time.Time{}, errors.New("invalid due date format: " + dateStr + "\n" +
					"Use this-" + rest + " or next-" + rest)
			}
			return wdTime, nil
		}
	}

	// Check for [weekday]
	if wdTime := weekDayStrToTime(lower, ""); !wdTime.IsZero() {
		return wdTime, nil
	}

	// Try YYYY-MM-DD, MM-DD, or DD
	if t, err := time.ParseInLocation("2006-01-02", dateStr, time.Local); err == nil {
		return t, nil
	}
	if t, ok := parseShortDate(dateStr, now); ok {
		return t, nil
	}

	return time.Time{}, errors.New("invalid due date format: " + dateStr + "\n" +
		"Expected format: YYYY-MM-DD, MM-DD or DD, relative date like 'next-monday', 'today', etc.")
}
