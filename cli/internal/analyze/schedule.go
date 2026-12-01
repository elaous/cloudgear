package analyze

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Schedule is a cron expression a function runs on, with the query it is called with when it has one.
type Schedule struct {
	Cron string
	// Query is sorted by name.
	Query []Option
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

// normalizeCron is normalizeCron in packages/functions/cron.ts: the five fields, checked and joined by single spaces.
func normalizeCron(expression string) (string, error) {
	if !asciiOnly(expression) {
		return "", unsupported("a cron expression with non-ASCII characters")
	}
	trimmed := trimASCII(expression)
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

// checkEventBridgeCron raises what toEventBridgeCron would: a day-of-week that matches no day, or both day fields restricted.
func checkEventBridgeCron(expression string) error {
	normalized, err := normalizeCron(expression)
	if err != nil {
		return err
	}
	fields := strings.Split(normalized, " ")
	dayOfMonth, dayOfWeek := fields[2], fields[4]
	days := map[int]bool{}
	restricted := false
	if dayOfWeek != "*" && dayOfWeek != "?" {
		restricted = true
		for _, part := range strings.Split(dayOfWeek, ",") {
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
			first := values[0]
			from, to := first, first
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
		if len(days) == 0 {
			return fmt.Errorf(`Invalid cron "%s": day-of-week "%s" matches no day`, expression, dayOfWeek)
		}
	}
	weekRestricted := restricted && len(days) < 7
	monthRestricted := dayOfMonth != "*" && dayOfMonth != "?"
	if monthRestricted && weekRestricted {
		return fmt.Errorf(`Invalid cron "%s": EventBridge cannot restrict both day-of-month and day-of-week`, expression)
	}
	return nil
}

func (a *Analyzer) isCronTag(n *tsfront.Node) bool {
	if n == nil || n.Type != "call_expression" {
		return false
	}
	args := n.ChildByField("arguments")
	if args == nil || args.Type != "template_string" {
		return false
	}
	tag := n.ChildByField("function")
	if tag == nil || tag.Type != "identifier" {
		return false
	}
	id := a.P.RefIdentity(tag)
	return id != nil && id.Package == "@cloudgear/functions" && id.Kind == "FunctionDeclaration" && id.Name == "cron"
}

func (a *Analyzer) readCron(n *tsfront.Node, at string) (string, error) {
	if n != nil && n.Type == "binary_expression" && strings.Contains(n.Text(), "`") {
		return "", unsupported("a type argument on cron")
	}
	if n == nil || !a.isCronTag(n) {
		got := "nothing"
		if n != nil {
			got = n.Text()
		}
		return "", fmt.Errorf("%s: a schedule must be cron`...` from @cloudgear/functions, got: %s", at, got)
	}
	template := n.ChildByField("arguments")
	if template.HasChildOfType("template_substitution") {
		return "", fmt.Errorf("%s: cron`...` cannot contain ${} substitutions", at)
	}
	text, ok := template.StringValue()
	if !ok {
		return "", unsupported("a cron expression with escapes")
	}
	wrap := func(err error) error {
		if _, isUnsupported := err.(*Unsupported); isUnsupported {
			return err
		}
		return fmt.Errorf("%s: %s", at, err.Error())
	}
	if err := checkEventBridgeCron(text); err != nil {
		return "", wrap(err)
	}
	normalized, err := normalizeCron(text)
	if err != nil {
		return "", wrap(err)
	}
	return normalized, nil
}

var (
	queryName  = regexp.MustCompile(`^[A-Za-z0-9_.:/-]+$`)
	queryValue = regexp.MustCompile(`^[A-Za-z0-9_.:/-]*$`)
)

func (a *Analyzer) readSchedule(n *tsfront.Node, at string) (Schedule, error) {
	if n == nil || n.Type != "object" {
		cron, err := a.readCron(n, at)
		return Schedule{Cron: cron}, err
	}
	var cronNode *tsfront.Node
	var query []Option
	for _, prop := range n.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return Schedule{}, fmt.Errorf("%s: spread in a schedule cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return Schedule{}, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		var value *tsfront.Node
		if prop.Type == "pair" {
			value = prop.ChildByField("value")
			if kn := prop.ChildByField("key"); kn != nil && kn.Type == "number" && !plainInteger.MatchString(kn.Text()) {
				return Schedule{}, unsupported("a numeric key written in another form")
			}
		}
		hasKey := prop.Type == "pair" || prop.Type == "shorthand_property_identifier" || (prop.Type == "method_definition" && !prop.HasChildOfType("get") && !prop.HasChildOfType("set"))
		if !hasKey {
			key = "undefined"
		}
		switch key {
		case "cron":
			cronNode = value
		case "query":
			if value == nil || value.Type != "object" {
				return Schedule{}, fmt.Errorf("%s: a schedule's query must be an object literal of strings", at)
			}
			var pairs []Option
			for _, entry := range value.NamedChildren() {
				if entry.Type == "comment" {
					continue
				}
				name, entryComputed := "", false
				if entry.Type == "pair" {
					name, entryComputed = propName(entry)
				}
				if entryComputed {
					return Schedule{}, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(entry.File.Path), entry.Line())
				}
				if name == "" || entry.Type != "pair" {
					return Schedule{}, fmt.Errorf(`%s: a schedule's query entries must be name: "value"`, at)
				}
				if kn := entry.ChildByField("key"); kn != nil && kn.Type == "number" {
					return Schedule{}, unsupported("a numeric query name")
				}
				text, err := secretString(entry.ChildByField("value"), fmt.Sprintf("%s: query %s", at, name))
				if err != nil {
					return Schedule{}, err
				}
				if !queryName.MatchString(name) || !queryValue.MatchString(text) || name == "__proto__" {
					return Schedule{}, fmt.Errorf("%s: query %s=%s may only use letters, digits and _ . : / -", at, name, text)
				}
				for _, p := range pairs {
					if p.Key == name {
						return Schedule{}, fmt.Errorf("%s: query %s is given twice", at, name)
					}
				}
				pairs = append(pairs, Option{name, text})
			}
			sort.SliceStable(pairs, func(i, j int) bool { return icuCompare(pairs[i].Key, pairs[j].Key) < 0 })
			query = pairs
		default:
			return Schedule{}, fmt.Errorf(`%s: a schedule takes cron and query, not "%s"`, at, key)
		}
	}
	cron, err := a.readCron(cronNode, at)
	if err != nil {
		return Schedule{}, err
	}
	return Schedule{Cron: cron, Query: query}, nil
}

func (a *Analyzer) readSchedules(n *tsfront.Node, at string) ([]Schedule, error) {
	items := []*tsfront.Node{n}
	if n != nil && n.Type == "array" {
		var err error
		if items, err = a.arrayItems(n, at); err != nil {
			return nil, err
		}
	}
	var out []Schedule
	for _, item := range items {
		if item == nil && n != nil {
			return nil, fmt.Errorf("%s: a schedule must be cron`...` from @cloudgear/functions, got: ", at)
		}
		s, err := a.readSchedule(item, at)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (a *Analyzer) readScheduleOption(options *tsfront.Node, at string) ([]Schedule, error) {
	prop, err := a.namedProperty(options, "schedule")
	if err != nil || prop == nil {
		return nil, err
	}
	var value *tsfront.Node
	if prop.Type == "pair" {
		value = prop.ChildByField("value")
	}
	return a.readSchedules(value, at)
}

func sameSchedule(x, y Schedule) bool {
	if x.Cron != y.Cron || len(x.Query) != len(y.Query) {
		return false
	}
	for i := range x.Query {
		if x.Query[i] != y.Query[i] {
			return false
		}
	}
	return true
}

func addSchedules(fn *Function, schedules []Schedule) {
	for _, s := range schedules {
		found := false
		for _, existing := range fn.Schedules {
			if sameSchedule(existing, s) {
				found = true
			}
		}
		if !found {
			fn.Schedules = append(fn.Schedules, s)
		}
	}
}

func (a *Analyzer) isScheduleDecorator(dec *tsfront.Node) bool {
	var call *tsfront.Node
	for _, c := range dec.Children {
		if c.Type == "call_expression" {
			call = c
		}
	}
	if !isCall(call) {
		return false
	}
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "identifier" {
		return false
	}
	id := a.P.RefIdentity(callee)
	return id != nil && id.Package == "@cloudgear/functions" && id.Name == "schedule" && id.Kind == "FunctionDeclaration"
}

type scheduledMethod struct {
	node      *tsfront.Node
	label     string
	schedules []Schedule
}

// findScheduledMethods lists the methods with @schedule decorators, in project file order.
func (a *Analyzer) findScheduledMethods() ([]scheduledMethod, error) {
	var found []scheduledMethod
	for _, f := range a.files {
		var methods []*tsfront.Node
		f.Root.Walk(func(n *tsfront.Node) bool {
			if n.Type == "method_definition" {
				methods = append(methods, n)
			}
			return true
		})
		for _, method := range methods {
			if method.HasChildOfType("get") || method.HasChildOfType("set") || memberNameOf(method) == "constructor" {
				continue
			}
			var decorators []*tsfront.Node
			for _, dec := range methodDecorators(method) {
				if a.isScheduleDecorator(dec) {
					decorators = append(decorators, dec)
				}
			}
			if len(decorators) == 0 {
				continue
			}
			if cls := method.Parent; cls != nil && cls.Parent != nil && cls.Parent.Type == "class" && cls.Parent.Parent != nil && cls.Parent.Parent.Type == "export_statement" {
				return nil, unsupported("@schedule in an anonymous default-exported class")
			}
			if method.Parent == nil || !isClassNode(method.Parent.Parent) {
				return nil, fmt.Errorf("%s: @schedule applies to a method of a class declaration", a.whereDecl(method))
			}
			var schedules []Schedule
			for _, dec := range decorators {
				var call *tsfront.Node
				for _, c := range dec.Children {
					if c.Type == "call_expression" {
						call = c
					}
				}
				var arg *tsfront.Node
				if args := arguments(call); len(args) > 0 {
					arg = args[0]
				}
				part, err := a.readSchedules(arg, a.where(dec)+": @schedule")
				if err != nil {
					return nil, err
				}
				schedules = append(schedules, part...)
			}
			found = append(found, scheduledMethod{node: method, label: memberNameOf(method), schedules: schedules})
		}
	}
	return found, nil
}
