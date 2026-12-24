package schedules

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronExpr represents a parsed 5-field standard cron expression:
// minute (0-59), hour (0-23), day-of-month (1-31), month (1-12), day-of-week (0-6, Sun=0 or 7).
type CronExpr struct {
	raw    string
	minute [60]bool
	hour   [24]bool
	dom    [32]bool
	month  [13]bool
	dow    [7]bool
}

// ParseCron parses and validates a 5-field cron expression.
func ParseCron(expr string) (CronExpr, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return CronExpr{}, fmt.Errorf("cron expression must have 5 fields, got %d", len(fields))
	}
	var c CronExpr
	c.raw = strings.Join(fields, " ")

	if err := parseField(fields[0], 0, 59, c.minute[:], false); err != nil {
		return CronExpr{}, fmt.Errorf("minute field: %w", err)
	}
	if err := parseField(fields[1], 0, 23, c.hour[:], false); err != nil {
		return CronExpr{}, fmt.Errorf("hour field: %w", err)
	}
	if err := parseField(fields[2], 1, 31, c.dom[:], false); err != nil {
		return CronExpr{}, fmt.Errorf("day-of-month field: %w", err)
	}
	if err := parseField(fields[3], 1, 12, c.month[:], false); err != nil {
		return CronExpr{}, fmt.Errorf("month field: %w", err)
	}
	if err := parseField(fields[4], 0, 7, c.dow[:], true); err != nil {
		return CronExpr{}, fmt.Errorf("day-of-week field: %w", err)
	}
	return c, nil
}

// Matches reports whether t (converted to loc if non-nil) matches the cron expression.
func (c CronExpr) Matches(t time.Time, loc *time.Location) bool {
	if loc != nil {
		t = t.In(loc)
	}
	return c.minute[t.Minute()] &&
		c.hour[t.Hour()] &&
		c.dom[t.Day()] &&
		c.month[int(t.Month())] &&
		c.dow[int(t.Weekday())]
}

func parseField(field string, minVal, maxVal int, dst []bool, isDOW bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty token in %q", field)
		}
		step := 1
		rangePart := part
		if idx := strings.IndexByte(part, '/'); idx >= 0 {
			var err error
			step, err = strconv.Atoi(part[idx+1:])
			if err != nil || step <= 0 {
				return fmt.Errorf("invalid step in %q", part)
			}
			rangePart = part[:idx]
		}
		var lo, hi int
		if rangePart == "*" {
			lo, hi = minVal, maxVal
		} else if idx := strings.IndexByte(rangePart, '-'); idx >= 0 {
			var err error
			lo, err = strconv.Atoi(rangePart[:idx])
			if err != nil {
				return fmt.Errorf("invalid range start in %q", part)
			}
			hi, err = strconv.Atoi(rangePart[idx+1:])
			if err != nil {
				return fmt.Errorf("invalid range end in %q", part)
			}
		} else {
			v, err := strconv.Atoi(rangePart)
			if err != nil {
				return fmt.Errorf("invalid value %q", part)
			}
			lo, hi = v, v
			if step > 1 {
				hi = maxVal
			}
		}
		if lo < minVal || hi > maxVal || lo > hi {
			return fmt.Errorf("value out of bounds [%d,%d] in %q", minVal, maxVal, part)
		}
		for v := lo; v <= hi; v += step {
			idx := v
			if isDOW && idx == 7 {
				idx = 0
			}
			if idx >= 0 && idx < len(dst) {
				dst[idx] = true
			}
		}
	}
	return nil
}
