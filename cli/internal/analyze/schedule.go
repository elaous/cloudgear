package analyze

import (
	"errors"
	"fmt"
	"regexp"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/cron"
)

// Schedule is a cron expression a function runs on, with the query it is called with when it has one.
type Schedule struct {
	Cron string
	// Query is sorted by name.
	Query []Option
}

// normalizeCron is normalizeCron in ts/packages/functions/cron.ts.
func normalizeCron(expression string) (string, error) {
	out, err := cron.Normalize(expression)
	return out, mapCron(err)
}

// checkEventBridgeCron raises what toEventBridgeCron would.
func checkEventBridgeCron(expression string) error {
	_, err := cron.ToEventBridge(expression)
	return mapCron(err)
}

func mapCron(err error) error {
	var declined *cron.Declined
	if errors.As(err, &declined) {
		return &Unsupported{What: declined.What}
	}
	return err
}

// cronTagged splits cron`...` into its tag and template. The grammar reads cron<Type>`...` as two comparisons, so that
// shape, with a plain type name between the brackets, is split too.
func cronTagged(n *tsfront.Node) (tag, template *tsfront.Node) {
	if n == nil {
		return nil, nil
	}
	if n.Type == "call_expression" {
		args := n.ChildByField("arguments")
		if args == nil || args.Type != "template_string" {
			return nil, nil
		}
		return n.ChildByField("function"), args
	}
	if n.Type == "binary_expression" {
		outer, inner := n.ChildByField("operator"), n.ChildByField("left")
		right := n.ChildByField("right")
		if outer == nil || outer.Type != ">" || right == nil || right.Type != "template_string" || inner == nil || inner.Type != "binary_expression" {
			return nil, nil
		}
		if op := inner.ChildByField("operator"); op == nil || op.Type != "<" {
			return nil, nil
		}
		if typ := inner.ChildByField("right"); typ == nil || (typ.Type != "identifier" && typ.Type != "predefined_type" && typ.Type != "type_identifier") {
			return nil, nil
		}
		return inner.ChildByField("left"), right
	}
	return nil, nil
}

func (a *Analyzer) isCronTag(n *tsfront.Node) bool {
	tag, _ := cronTagged(n)
	if tag == nil || tag.Type != "identifier" {
		return false
	}
	id := a.P.RefIdentity(tag)
	return id != nil && id.Package == "@cloudgear/functions" && id.Kind == "FunctionDeclaration" && id.Name == "cron"
}

// CronDecl is a cron`...` tag as written.
type CronDecl struct{ At, Text string }

func (a *Analyzer) readCronDecl(n *tsfront.Node, at string) (*CronDecl, error) {
	if n == nil || !a.isCronTag(n) {
		got := "nothing"
		if n != nil {
			got = n.Text()
		}
		return nil, fmt.Errorf("%s: a schedule must be cron`...` from @cloudgear/functions, got: %s", at, got)
	}
	_, template := cronTagged(n)
	if template.HasChildOfType("template_substitution") {
		return nil, fmt.Errorf("%s: cron`...` cannot contain ${} substitutions", at)
	}
	text, ok := template.StringValue()
	if !ok {
		return nil, unsupported("a cron expression with escapes")
	}
	return &CronDecl{At: at, Text: text}, nil
}

func (c *CronDecl) validate() (string, error) {
	wrap := func(err error) error {
		if _, isUnsupported := err.(*Unsupported); isUnsupported {
			return err
		}
		return fmt.Errorf("%s: %s", c.At, err.Error())
	}
	if err := checkEventBridgeCron(c.Text); err != nil {
		return "", wrap(err)
	}
	normalized, err := normalizeCron(c.Text)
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
		d, err := a.readCronDecl(n, at)
		if err != nil {
			return Schedule{}, err
		}
		cron, err := d.validate()
		return Schedule{Cron: cron}, err
	}
	d, err := a.readScheduleDecl(n, at)
	if err != nil {
		return Schedule{}, err
	}
	return d.validate()
}

// ScheduleDecl is a schedule object as written.
type ScheduleDecl struct {
	Cron  *CronDecl
	Query []Option
}

func (d *ScheduleDecl) validate() (Schedule, error) {
	cron, err := d.Cron.validate()
	if err != nil {
		return Schedule{}, err
	}
	sort.SliceStable(d.Query, func(i, j int) bool { return collate.Compare(d.Query[i].Key, d.Query[j].Key) < 0 })
	return Schedule{Cron: cron, Query: d.Query}, nil
}

func (a *Analyzer) readScheduleDecl(n *tsfront.Node, at string) (*ScheduleDecl, error) {
	var cronNode *tsfront.Node
	var query []Option
	for _, prop := range n.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread in a schedule cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		var value *tsfront.Node
		if prop.Type == "pair" {
			value = prop.ChildByField("value")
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
				return nil, fmt.Errorf("%s: a schedule's query must be an object literal of strings", at)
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
					return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(entry.File.Path), entry.Line())
				}
				if name == "" || entry.Type != "pair" {
					return nil, fmt.Errorf(`%s: a schedule's query entries must be name: "value"`, at)
				}
				if kn := entry.ChildByField("key"); kn != nil && kn.Type == "number" {
					return nil, unsupported("a numeric query name")
				}
				text, err := secretString(entry.ChildByField("value"), fmt.Sprintf("%s: query %s", at, name))
				if err != nil {
					return nil, err
				}
				if !queryName.MatchString(name) || !queryValue.MatchString(text) || name == "__proto__" {
					return nil, fmt.Errorf("%s: query %s=%s may only use letters, digits and _ . : / -", at, name, text)
				}
				for _, p := range pairs {
					if p.Key == name {
						return nil, fmt.Errorf("%s: query %s is given twice", at, name)
					}
				}
				pairs = append(pairs, Option{name, text})
			}
			query = pairs
		default:
			return nil, fmt.Errorf(`%s: a schedule takes cron and query, not "%s"`, at, key)
		}
	}
	cron, err := a.readCronDecl(cronNode, at)
	if err != nil {
		return nil, err
	}
	return &ScheduleDecl{Cron: cron, Query: query}, nil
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
