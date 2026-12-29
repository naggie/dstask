package dstask

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestParseDuePeriod(t *testing.T) {
	// use a time zone with DST so that the DST cases below test something
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("time zone Europe/Berlin not available")
	}

	local := time.Local
	time.Local = berlin
	defer func() { time.Local = local }()

	date := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.Local)
	}
	saturdayNight := date(2026, 11, 21).Add(23 * time.Hour)

	tests := []struct {
		now        time.Time
		period     string
		start, end time.Time
	}{
		// Monday, Sunday and Saturday
		{date(2026, 11, 16), "this-week", date(2026, 11, 16), date(2026, 11, 22)},
		{date(2026, 11, 22), "this-week", date(2026, 11, 16), date(2026, 11, 22)},
		{saturdayNight, "this-week", date(2026, 11, 16), date(2026, 11, 22)},
		{date(2026, 11, 16), "next-week", date(2026, 11, 23), date(2026, 11, 29)},
		{date(2026, 11, 22), "next-week", date(2026, 11, 23), date(2026, 11, 29)},
		// week across the turn of the year
		{date(2026, 12, 31), "this-week", date(2026, 12, 28), date(2027, 1, 3)},
		{date(2026, 12, 31), "next-week", date(2027, 1, 4), date(2027, 1, 10)},
		// months
		{date(2026, 11, 30), "this-month", date(2026, 11, 1), date(2026, 11, 30)},
		{date(2026, 12, 15), "this-month", date(2026, 12, 1), date(2026, 12, 31)},
		{date(2026, 12, 31), "next-month", date(2027, 1, 1), date(2027, 1, 31)},
		{date(2027, 1, 31), "next-month", date(2027, 2, 1), date(2027, 2, 28)},
		{date(2028, 1, 31), "next-month", date(2028, 2, 1), date(2028, 2, 29)},
		// DST changes in Europe
		{date(2026, 3, 29), "this-week", date(2026, 3, 23), date(2026, 3, 29)},
		{date(2026, 10, 25), "this-week", date(2026, 10, 19), date(2026, 10, 25)},
	}

	for _, tc := range tests {
		start, end, ok := parseDuePeriod("due:"+tc.period, tc.now)
		assert.True(t, ok)
		assert.Equal(t, tc.start, start, "%s at %s", tc.period, tc.now)
		assert.Equal(t, tc.end, end, "%s at %s", tc.period, tc.now)
	}

	for _, dueStr := range []string{"due:today", "due.before:this-week", "due:week"} {
		_, _, ok := parseDuePeriod(dueStr, date(2026, 11, 16))
		assert.False(t, ok, dueStr)
	}
}

func TestParseStrToDateWeekdaySelector(t *testing.T) {
	tests := []struct {
		dateStr string
		weekday time.Weekday
		valid   bool
	}{
		{"monday", time.Monday, true},
		{"fri", time.Friday, true},
		{"this-friday", time.Friday, true},
		{"this-fri", time.Friday, true},
		{"next-tuesday", time.Tuesday, true},
		{"Next-Monday", time.Monday, true},
		{"last-friday", 0, false},
		{"last-monday", 0, false},
		{"nxt-monday", 0, false},
		{"foo-wed", 0, false},
	}

	for _, tc := range tests {
		due, err := ParseStrToDate(tc.dateStr)
		if !tc.valid {
			assert.Error(t, err, tc.dateStr)
			continue
		}
		assert.NoError(t, err, tc.dateStr)
		assert.Equal(t, tc.weekday, due.Weekday(), tc.dateStr)
	}
}

func TestParseShortDate(t *testing.T) {
	date := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.Local)
	}

	tests := []struct {
		now     time.Time
		dateStr string
		want    time.Time // zero if the date does not exist
	}{
		{date(2026, 12, 24), "12-31", date(2026, 12, 31)},
		{date(2026, 12, 24), "31", date(2026, 12, 31)},
		{date(2026, 12, 24), "02-28", date(2026, 2, 28)},
		{date(2028, 1, 10), "02-29", date(2028, 2, 29)},
		{date(2028, 2, 10), "29", date(2028, 2, 29)},
		{date(2026, 12, 24), "02-29", time.Time{}},
		{date(2028, 1, 10), "02-30", time.Time{}},
		{date(2026, 12, 24), "04-31", time.Time{}},
		{date(2026, 11, 10), "31", time.Time{}},
		{date(2027, 2, 10), "29", time.Time{}},
	}

	for _, tc := range tests {
		due, ok := parseShortDate(tc.dateStr, tc.now)
		assert.Equal(t, !tc.want.IsZero(), ok, "%s on %s", tc.dateStr, tc.now)
		assert.Equal(t, tc.want, due, "%s on %s", tc.dateStr, tc.now)
	}
}

func TestDuePeriodMidnightDST(t *testing.T) {
	beirut, err := time.LoadLocation("Asia/Beirut")
	if err != nil {
		t.Skip("time zone Asia/Beirut not available")
	}
	local := time.Local
	time.Local = beirut
	defer func() { time.Local = local }()

	// Sunday starts at 01:00. Both Mondays still start at midnight.
	date := func(day, hour int) time.Time {
		return time.Date(2026, time.March, day, hour, 0, 0, 0, beirut)
	}
	sunday := date(29, 12)
	start, end, ok := parseDuePeriod("due:this-week", sunday)
	assert.True(t, ok)
	assert.Equal(t, date(23, 0), start)
	week := Query{DateFilter: "after", Due: start, DueEnd: end}
	late := Task{Due: date(29, 23)}
	assert.True(t, late.MatchesFilter(week))
	monday := Task{Due: date(30, 0)}
	assert.False(t, monday.MatchesFilter(week))
	assert.False(t, monday.MatchesFilter(Query{DateFilter: "before", Due: end}))

	next, _, ok := parseDuePeriod("due:next-week", sunday)
	assert.True(t, ok)
	assert.Equal(t, date(30, 0), next)
}
