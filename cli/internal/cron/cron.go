// Package cron validates five-field cron expressions and converts them for EventBridge, as ts/packages/functions/cron.ts does.
package cron

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Declined says the expression has something the port cannot judge exactly like JavaScript.
type Declined struct{ What string }

func (d *Declined) Error() string { return "not supported yet: " + d.What }

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

type cronField struct {
	name     string
	min, max int
	names    []string
}

var cronFields = []cronField{
	{"minute", 0, 59, nil},
	{"hour", 0, 23, nil},
	{"day-of-month", 1, 31, nil},
	{"month", 1, 12, []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}},
	{"day-of-week", 0, 7, []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}},
}

var cronDays = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

var (
	cronPart  = regexp.MustCompile(`^(\*|[A-Za-z0-9]+(?:-[A-Za-z0-9]+)?)(?:/([0-9]+))?$`)
	cronDigit = regexp.MustCompile(`^[0-9]+$`)
	february  = regexp.MustCompile(`(?i)^(2|FEB)$`)
)

// jsInt is Number(digits) with anything beyond 15 digits treated as too large for every field.
func jsInt(digits string) (int, bool) {
	trimmed := strings.TrimLeft(digits, "0")
	if len(trimmed) > 15 {
		return 1 << 40, true
	}
	n := 0
	for _, c := range trimmed {
		n = n*10 + int(c-'0')
	}
	return n, true
}

func cronFieldValue(token string, spec cronField, field string) (int, error) {
	named := -1
	upper := strings.ToUpper(token)
	for i, n := range spec.names {
		if n == upper {
			named = i
			break
		}
	}
	value := -1
	valid := false
	switch {
	case named >= 0:
		value, valid = named, true
		if spec.name == "month" {
			value++
		}
	case cronDigit.MatchString(token):
		value, valid = jsInt(token)
	}
	if !valid || value < spec.min || value > spec.max {
		return 0, fmt.Errorf(`Invalid cron %s "%s": %s is outside %d-%d`, spec.name, field, token, spec.min, spec.max)
	}
	return value, nil
}

func parseCronField(field string, spec cronField) error {
	for _, part := range strings.Split(field, ",") {
		m := cronPart.FindStringSubmatch(part)
		if m == nil {
			return fmt.Errorf(`Invalid cron %s "%s"`, spec.name, field)
		}
		if m[2] != "" {
			if step, _ := jsInt(m[2]); step < 1 || step > spec.max {
				return fmt.Errorf(`Invalid cron %s step in "%s": expected 1-%d`, spec.name, field, spec.max)
			}
		}
		if m[1] == "*" {
			continue
		}
		bounds := strings.Split(m[1], "-")
		low, err := cronFieldValue(bounds[0], spec, field)
		if err != nil {
			return err
		}
		if len(bounds) > 1 {
			high, err := cronFieldValue(bounds[1], spec, field)
			if err != nil {
				return err
			}
			if low > high {
				return fmt.Errorf(`Invalid cron %s range "%s"`, spec.name, field)
			}
		}
	}
	return nil
}

// Normalize is normalizeCron in ts/packages/functions/cron.ts: the five fields, checked and joined by single spaces.
func Normalize(expression string) (string, error) {
	if !isASCII(expression) {
		return "", &Declined{What: "a cron expression with non-ASCII characters"}
	}
	trimmed := strings.Trim(expression, " \t\n\v\f\r")
	fields := strings.Fields(trimmed)
	if trimmed == "" {
		fields = []string{""}
	}
	if len(fields) != 5 {
		return "", fmt.Errorf(`Invalid cron "%s": expected 5 fields (minute hour day-of-month month day-of-week), got %d; seconds are not supported`, trimmed, len(fields))
	}
	for i, field := range fields {
		if err := parseCronField(field, cronFields[i]); err != nil {
			return "", err
		}
	}
	dayOfMonth, month := fields[2], fields[3]
	if february.MatchString(month) && cronDigit.MatchString(dayOfMonth) {
		if n, _ := jsInt(dayOfMonth); n > 29 {
			return "", fmt.Errorf(`Invalid cron "%s": February never has day %s`, trimmed, dayOfMonth)
		}
	}
	return strings.Join(fields, " "), nil
}

func startAt(field string, start int) string {
	parts := strings.Split(field, ",")
	for i, part := range parts {
		if strings.HasPrefix(part, "*/") {
			parts[i] = strconv.Itoa(start) + part[1:]
		}
	}
	return strings.Join(parts, ",")
}

// expandDaysOfWeek is nil for "*" and "?".
func expandDaysOfWeek(field string) map[int]bool {
	if field == "*" || field == "?" {
		return nil
	}
	days := map[int]bool{}
	for _, part := range strings.Split(field, ",") {
		rangeText, step, hasStep := strings.Cut(part, "/")
		tokens := strings.Split(rangeText, "-")
		values := make([]int, len(tokens))
		for i, token := range tokens {
			values[i] = -1
			for d, name := range cronDays {
				if name == strings.ToUpper(token) {
					values[i] = d
				}
			}
			if values[i] < 0 {
				values[i], _ = jsInt(token)
			}
		}
		from, to := values[0], values[0]
		if len(values) > 1 {
			to = values[1]
		}
		stepN := 1
		if hasStep && step != "" {
			stepN, _ = jsInt(step)
		}
		switch {
		case rangeText == "*":
			from, to = 0, 6
		case hasStep && step != "" && len(values) == 1:
			to = 7
		}
		for day := from; day <= to; day += stepN {
			days[day%7] = true
		}
	}
	return days
}

func renderDays(days map[int]bool) string {
	var numbers []int
	for d := range days {
		numbers = append(numbers, d+1)
	}
	sort.Ints(numbers)
	var parts []string
	for i := 0; i < len(numbers); {
		j := i
		for j+1 < len(numbers) && numbers[j+1] == numbers[j]+1 {
			j++
		}
		if j-i >= 2 {
			parts = append(parts, fmt.Sprintf("%d-%d", numbers[i], numbers[j]))
		} else {
			var group []string
			for _, n := range numbers[i : j+1] {
				group = append(group, strconv.Itoa(n))
			}
			parts = append(parts, strings.Join(group, ","))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// ToEventBridge is toEventBridgeCron in ts/packages/functions/cron.ts: EventBridge needs a year field and `?` in one day
// field.
func ToEventBridge(expression string) (string, error) {
	normalized, err := Normalize(expression)
	if err != nil {
		return "", err
	}
	fields := strings.Split(normalized, " ")
	minute, hour, dayOfMonth, month, dayOfWeek := fields[0], fields[1], fields[2], fields[3], fields[4]
	days := expandDaysOfWeek(dayOfWeek)
	if days != nil && len(days) == 0 {
		return "", fmt.Errorf(`Invalid cron "%s": day-of-week "%s" matches no day`, expression, dayOfWeek)
	}
	weekRestricted := days != nil && len(days) < 7
	monthRestricted := dayOfMonth != "*" && dayOfMonth != "?"
	if monthRestricted && weekRestricted {
		return "", fmt.Errorf(`Invalid cron "%s": EventBridge cannot restrict both day-of-month and day-of-week`, expression)
	}
	day, week := startAt(dayOfMonth, 1), "?"
	if weekRestricted {
		day, week = "?", renderDays(days)
	}
	return "cron(" + strings.Join([]string{startAt(minute, 0), startAt(hour, 0), day, strings.ToUpper(startAt(month, 1)), week, "*"}, " ") + ")", nil
}
