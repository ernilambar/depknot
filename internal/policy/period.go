// Package policy loads and normalizes package manager release-age policies.
package policy

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

var periodUnits = map[string]time.Duration{
	"second": time.Second,
	"minute": time.Minute,
	"hour":   time.Hour,
	"day":    24 * time.Hour,
	"week":   7 * 24 * time.Hour,
}

// ParsePeriod parses a Composer cooldown period: a non-negative integer number
// of seconds or a "<number> <unit>" duration string. Relative phrases and
// abbreviations such as "7d" are rejected.
func ParsePeriod(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty cooldown period")
	}
	fields := strings.Fields(s)
	if len(fields) == 1 {
		seconds, err := parseCount(fields[0])
		if err != nil {
			return 0, fmt.Errorf("cooldown period %q: %w", raw, err)
		}
		if seconds > math.MaxInt64/int64(time.Second) {
			return 0, fmt.Errorf("cooldown period %q overflows", raw)
		}
		return time.Duration(seconds) * time.Second, nil
	}
	if len(fields) != 2 {
		return 0, fmt.Errorf("cooldown period %q: want \"<number> <unit>\" or a number of seconds", raw)
	}
	unit, ok := periodUnits[strings.TrimSuffix(strings.ToLower(fields[1]), "s")]
	if !ok {
		return 0, fmt.Errorf("cooldown period %q: unknown unit %q", raw, fields[1])
	}
	count, err := parseCount(fields[0])
	if err != nil {
		return 0, fmt.Errorf("cooldown period %q: %w", raw, err)
	}
	if count > math.MaxInt64/int64(unit) {
		return 0, fmt.Errorf("cooldown period %q overflows", raw)
	}
	return time.Duration(count) * unit, nil
}

func parseCount(raw string) (int64, error) {
	if raw == "" {
		return 0, fmt.Errorf("missing number")
	}
	for i := range raw {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("invalid number %q", raw)
		}
	}
	count, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", raw)
	}
	return count, nil
}
