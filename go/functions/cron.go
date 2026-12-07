package functions

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type cronField struct {
	name     string
	min, max int
	names    []string
}

var cronFields = []cronField{
	{name: "minute", min: 0, max: 59},
	{name: "hour", min: 0, max: 23},
	{name: "day-of-month", min: 1, max: 31},
	{name: "month", min: 1, max: 12, names: []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}},
	{name: "day-of-week", min: 0, max: 7, names: []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}},
}

var (
	cronPart   = regexp.MustCompile(`^(\*|[A-Za-z0-9]+(?:-[A-Za-z0-9]+)?)(?:/(\d+))?$`)
	digits     = regexp.MustCompile(`^\d+$`)
	februaryRe = regexp.MustCompile(`(?i)^(2|FEB)$`)
)

// NormalizeCron validates a five-field UTC cron expression and returns it with single spaces.
func NormalizeCron(expression string) (string, error) {
	trimmed := strings.TrimFunc(expression, isJSSpace)
	fields := strings.FieldsFunc(trimmed, isJSSpace)
	if len(fields) == 0 {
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
	if februaryRe.MatchString(fields[3]) && digits.MatchString(fields[2]) {
		if day, _ := strconv.Atoi(fields[2]); day > 29 {
			return "", fmt.Errorf(`Invalid cron "%s": February never has day %s`, trimmed, fields[2])
		}
	}
	return strings.Join(fields, " "), nil
}

func parseCronField(field string, spec cronField) error {
	for _, part := range strings.Split(field, ",") {
		match := cronPart.FindStringSubmatch(part)
		if match == nil {
			return fmt.Errorf(`Invalid cron %s "%s"`, spec.name, field)
		}
		if match[2] != "" {
			if step, _ := strconv.Atoi(match[2]); step < 1 || step > spec.max {
				return fmt.Errorf(`Invalid cron %s step in "%s": expected 1-%d`, spec.name, field, spec.max)
			}
		}
		if match[1] == "*" {
			continue
		}
		var values []int
		for _, token := range strings.Split(match[1], "-") {
			value, err := cronValue(token, spec, field)
			if err != nil {
				return err
			}
			values = append(values, value)
		}
		if len(values) == 2 && values[0] > values[1] {
			return fmt.Errorf(`Invalid cron %s range "%s"`, spec.name, field)
		}
	}
	return nil
}

func cronValue(token string, spec cronField, field string) (int, error) {
	value := -1
	for i, name := range spec.names {
		if strings.EqualFold(name, token) {
			value = i
			if spec.name == "month" {
				value++
			}
		}
	}
	if value < 0 && digits.MatchString(token) {
		value, _ = strconv.Atoi(token)
	}
	if value < spec.min || value > spec.max {
		return 0, fmt.Errorf(`Invalid cron %s "%s": %s is outside %d-%d`, spec.name, field, token, spec.min, spec.max)
	}
	return value, nil
}

// isJSSpace matches the characters JavaScript's trim() and \s treat as whitespace.
func isJSSpace(r rune) bool {
	if r == 0x85 {
		return false
	}
	return unicode.IsSpace(r) || r == 0xFEFF
}
