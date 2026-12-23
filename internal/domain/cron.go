package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSchedule is a parsed standard 5-field cron expression (minute, hour, dom, month, dow).
// Fields support wildcards (*), steps (*/n, a-b/n, a/n), ranges (a-b), and comma lists (a,b,c),
// plus standard presets (@hourly, @daily, @midnight, @weekly, @monthly).
type CronSchedule struct {
	expr          string
	minutes       uint64 // bits 0..59
	hours         uint32 // bits 0..23
	dom           uint32 // bits 1..31
	months        uint16 // bits 1..12
	dow           uint8  // bits 0..6 (0=Sunday)
	domRestricted bool
	dowRestricted bool
}

// ParseCron parses and validates a standard 5-field cron expression.
func ParseCron(raw string) (CronSchedule, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return CronSchedule{}, fmt.Errorf("%w: cron expression is required", ErrInvalidInput)
	}

	expanded := trimmed
	switch strings.ToLower(trimmed) {
	case "@hourly":
		expanded = "0 * * * *"
	case "@daily", "@midnight":
		expanded = "0 0 * * *"
	case "@weekly":
		expanded = "0 0 * * 0"
	case "@monthly":
		expanded = "0 0 1 * *"
	}

	fields := strings.Fields(expanded)
	if len(fields) != 5 {
		return CronSchedule{}, fmt.Errorf("%w: cron expression must have 5 fields (minute hour day-of-month month day-of-week), got %d", ErrInvalidInput, len(fields))
	}

	minutes, _, err := parseCronField(fields[0], 0, 59, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid cron minute %q: %w", ErrInvalidInput, fields[0], err)
	}
	hours, _, err := parseCronField(fields[1], 0, 23, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid cron hour %q: %w", ErrInvalidInput, fields[1], err)
	}
	dom, domRestricted, err := parseCronField(fields[2], 1, 31, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid cron day-of-month %q: %w", ErrInvalidInput, fields[2], err)
	}
	months, _, err := parseCronField(fields[3], 1, 12, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid cron month %q: %w", ErrInvalidInput, fields[3], err)
	}
	dow, dowRestricted, err := parseCronField(fields[4], 0, 7, true)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid cron day-of-week %q: %w", ErrInvalidInput, fields[4], err)
	}

	sched := CronSchedule{
		expr:          trimmed,
		minutes:       minutes,
		hours:         uint32(hours),  //nolint:gosec // bounded to bits 0..23
		dom:           uint32(dom),    //nolint:gosec // bounded to bits 1..31
		months:        uint16(months), //nolint:gosec // bounded to bits 1..12
		dow:           uint8(dow),     //nolint:gosec // bounded to bits 0..6
		domRestricted: domRestricted,
		dowRestricted: dowRestricted,
	}
	// Verify that at least one valid calendar date exists (e.g. reject "0 0 31 2 *").
	if _, ok := sched.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); !ok {
		return CronSchedule{}, fmt.Errorf("%w: cron expression %q never matches a valid calendar date", ErrInvalidInput, trimmed)
	}
	return sched, nil
}

// String returns the original trimmed cron expression.
func (s CronSchedule) String() string {
	return s.expr
}

// Next returns the earliest time strictly after t (in t's location) matching the schedule.
// Returns (zero, false) if no matching time exists within 5 years.
func (s CronSchedule) Next(after time.Time) (time.Time, bool) {
	loc := after.Location()
	// Advance to the start of the next whole minute.
	t := after.Truncate(time.Minute).Add(time.Minute)
	if t.Location() != loc {
		t = t.In(loc)
	}
	limitYear := t.Year() + 5

	for t.Year() <= limitYear {
		if !s.matchMonth(t.Month()) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.matchDay(t.Day(), t.Weekday()) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.matchHour(t.Hour()) {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !s.matchMinute(t.Minute()) {
			t = t.Add(time.Minute)
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

func (s CronSchedule) matchMonth(m time.Month) bool {
	return (s.months & (1 << uint(m))) != 0 //nolint:gosec // m is 1..12
}

func (s CronSchedule) matchDay(day int, wd time.Weekday) bool {
	domMatch := (s.dom & (1 << uint(day))) != 0 //nolint:gosec // day is 1..31
	dowMatch := (s.dow & (1 << uint(wd))) != 0  //nolint:gosec // wd is 0..6
	if s.domRestricted && s.dowRestricted {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

func (s CronSchedule) matchHour(h int) bool {
	return (s.hours & (1 << uint(h))) != 0 //nolint:gosec // h is 0..23
}

func (s CronSchedule) matchMinute(m int) bool {
	return (s.minutes & (1 << uint(m))) != 0 //nolint:gosec // m is 0..59
}

func parseCronField(field string, minVal, maxVal int, wrapSunday bool) (uint64, bool, error) {
	if field == "" {
		return 0, false, fmt.Errorf("empty field")
	}
	var mask uint64
	restricted := false
	parts := strings.Split(field, ",")
	for _, part := range parts {
		if part == "" {
			return 0, false, fmt.Errorf("empty list item")
		}
		rangeExpr := part
		step := 1
		if slashIdx := strings.IndexByte(part, '/'); slashIdx >= 0 {
			rangeExpr = part[:slashIdx]
			stepStr := part[slashIdx+1:]
			if stepStr == "" || strings.ContainsRune(stepStr, '/') {
				return 0, false, fmt.Errorf("invalid step in %q", part)
			}
			parsedStep, err := strconv.Atoi(stepStr)
			if err != nil || parsedStep <= 0 {
				return 0, false, fmt.Errorf("step must be a positive integer in %q", part)
			}
			step = parsedStep
		}

		var start, end int
		switch {
		case rangeExpr == "*":
			start, end = minVal, maxVal
			if wrapSunday {
				end = 6
			}
			if step > 1 {
				restricted = true
			}
		case strings.ContainsRune(rangeExpr, '-'):
			restricted = true
			bounds := strings.Split(rangeExpr, "-")
			if len(bounds) != 2 || bounds[0] == "" || bounds[1] == "" {
				return 0, false, fmt.Errorf("invalid range %q", rangeExpr)
			}
			var err error
			start, err = strconv.Atoi(bounds[0])
			if err != nil {
				return 0, false, fmt.Errorf("invalid range start %q", bounds[0])
			}
			end, err = strconv.Atoi(bounds[1])
			if err != nil {
				return 0, false, fmt.Errorf("invalid range end %q", bounds[1])
			}
			if start < minVal || start > maxVal || end < minVal || end > maxVal || start > end {
				return 0, false, fmt.Errorf("range %d-%d out of bounds [%d,%d]", start, end, minVal, maxVal)
			}
		default:
			restricted = true
			v, err := strconv.Atoi(rangeExpr)
			if err != nil {
				return 0, false, fmt.Errorf("invalid number %q", rangeExpr)
			}
			if v < minVal || v > maxVal {
				return 0, false, fmt.Errorf("value %d out of bounds [%d,%d]", v, minVal, maxVal)
			}
			start = v
			if strings.ContainsRune(part, '/') {
				end = maxVal
				if wrapSunday {
					end = 6
				}
			} else {
				end = v
			}
		}

		for v := start; v <= end; v += step {
			bit := v
			if wrapSunday && bit == 7 {
				bit = 0
			}
			mask |= 1 << uint(bit) //nolint:gosec // bounded by [minVal, maxVal] <= 59
		}
	}
	if mask == 0 {
		return 0, false, fmt.Errorf("empty match set")
	}
	return mask, restricted, nil
}
