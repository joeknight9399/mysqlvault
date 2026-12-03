package scheduler

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type CronSpec struct {
	every   time.Duration
	minutes map[int]bool
	hours   map[int]bool
	dom     map[int]bool
	months  map[int]bool
	dow     map[int]bool
	domStar bool
	dowStar bool
}

func ParseCron(expr string) (*CronSpec, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil, fmt.Errorf("cron expression cannot be empty")
	}

	if strings.HasPrefix(trimmed, "@") {
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "@every ") {
			d, err := time.ParseDuration(strings.TrimSpace(trimmed[7:]))
			if err != nil || d < time.Minute {
				return nil, fmt.Errorf("invalid @every interval %q (minimum 1m)", expr)
			}
			return &CronSpec{every: d}, nil
		}
		switch lower {
		case "@hourly":
			trimmed = "0 * * * *"
		case "@daily", "@midnight":
			trimmed = "0 0 * * *"
		case "@weekly":
			trimmed = "0 0 * * 0"
		case "@monthly":
			trimmed = "0 0 1 * *"
		default:
			return nil, fmt.Errorf("unsupported cron macro %q", expr)
		}
	}

	fields := strings.Fields(trimmed)
	if len(fields) != 5 {
		return nil, fmt.Errorf("expected 5 cron fields (min hour dom month dow), got %d in %q", len(fields), expr)
	}

	mins, err := parseField(fields[0], 0, 59, false)
	if err != nil {
		return nil, fmt.Errorf("minute field: %w", err)
	}
	hrs, err := parseField(fields[1], 0, 23, false)
	if err != nil {
		return nil, fmt.Errorf("hour field: %w", err)
	}
	dom, err := parseField(fields[2], 1, 31, false)
	if err != nil {
		return nil, fmt.Errorf("day-of-month field: %w", err)
	}
	months, err := parseField(fields[3], 1, 12, false)
	if err != nil {
		return nil, fmt.Errorf("month field: %w", err)
	}
	dow, err := parseField(fields[4], 0, 7, true)
	if err != nil {
		return nil, fmt.Errorf("day-of-week field: %w", err)
	}

	return &CronSpec{
		minutes: mins,
		hours:   hrs,
		dom:     dom,
		months:  months,
		dow:     dow,
		domStar: fields[2] == "*",
		dowStar: fields[4] == "*",
	}, nil
}

func (c *CronSpec) Next(from time.Time) (time.Time, error) {
	if c.every > 0 {
		return from.UTC().Truncate(time.Minute).Add(c.every), nil
	}

	candidate := from.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := candidate.AddDate(4, 0, 0) // Search up to 4 years (covers leap years)

	for candidate.Before(limit) {
		if !c.months[int(candidate.Month())] {
			candidate = time.Date(candidate.Year(), candidate.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.dayMatches(candidate) {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.hours[candidate.Hour()] {
			candidate = candidate.Truncate(time.Hour).Add(time.Hour)
			continue
		}
		if !c.minutes[candidate.Minute()] {
			candidate = candidate.Add(time.Minute)
			continue
		}
		return candidate, nil
	}
	return time.Time{}, fmt.Errorf("no matching schedule time found within 4 years")
}

func (c *CronSpec) dayMatches(t time.Time) bool {
	domMatch := c.dom[t.Day()]
	dowMatch := c.dow[int(t.Weekday())]
	if c.domStar && c.dowStar {
		return true
	}
	if c.domStar {
		return dowMatch
	}
	if c.dowStar {
		return domMatch
	}
	// Standard Vixie cron semantics: when both DOM and DOW are restricted, either matching triggers.
	return domMatch || dowMatch
}

func parseField(field string, minVal, maxVal int, wrapSunday bool) (map[int]bool, error) {
	allowed := make(map[int]bool)
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty list token")
		}

		step := 1
		rangeExpr := part
		if slashIdx := strings.IndexByte(part, '/'); slashIdx != -1 {
			var err error
			step, err = strconv.Atoi(part[slashIdx+1:])
			if err != nil || step <= 0 {
				return nil, fmt.Errorf("invalid step in %q", part)
			}
			rangeExpr = part[:slashIdx]
		}

		var start, end int
		if rangeExpr == "*" {
			start, end = minVal, maxVal
		} else if dashIdx := strings.IndexByte(rangeExpr, '-'); dashIdx != -1 {
			var err1, err2 error
			start, err1 = strconv.Atoi(rangeExpr[:dashIdx])
			end, err2 = strconv.Atoi(rangeExpr[dashIdx+1:])
			if err1 != nil || err2 != nil || start < minVal || end > maxVal || start > end {
				return nil, fmt.Errorf("invalid range %q", part)
			}
		} else {
			val, err := strconv.Atoi(rangeExpr)
			if err != nil || val < minVal || val > maxVal {
				return nil, fmt.Errorf("value %q out of range [%d..%d]", part, minVal, maxVal)
			}
			start, end = val, val
		}

		for v := start; v <= end; v += step {
			norm := v
			if wrapSunday && norm == 7 {
				norm = 0
			}
			allowed[norm] = true
		}
	}
	return allowed, nil
}