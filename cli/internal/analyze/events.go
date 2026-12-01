package analyze

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Bus is a declared EventBus; the name "default" is the account's default bus.
type Bus struct {
	Name string
	File string
	Line int
}

// EventTrigger is an event a function runs on.
type EventTrigger struct {
	Bus, Type, Source string
	HasSource         bool
}

var (
	busNamePattern   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)
	eventTypePattern = regexp.MustCompile(`^[A-Za-z0-9._:/ -]{1,128}$`)
)

func assertBusName(name string) error {
	if name == "default" {
		return fmt.Errorf(`The bus name "default" is the account default bus; omit the name to use it`)
	}
	if !busNamePattern.MatchString(name) {
		return fmt.Errorf(`Invalid bus name "%s": use letters, digits, "." "_" and "-"`, name)
	}
	return nil
}

func assertEventType(t string) error {
	if !eventTypePattern.MatchString(t) {
		return fmt.Errorf(`Invalid event type "%s": use letters, digits, spaces and . _ : / -`, t)
	}
	return nil
}

func assertEventSource(source string) error {
	if !eventTypePattern.MatchString(source) {
		return fmt.Errorf(`Invalid event source "%s": use letters, digits, spaces and . _ : / -`, source)
	}
	if len(source) >= 4 && source[:4] == "aws." {
		return fmt.Errorf(`Event source "%s" is reserved: "aws." sources come from AWS services`, source)
	}
	return nil
}

// readBusDecls reads every `new EventBus(...)`, which must be assigned to a variable.
func (a *Analyzer) readBusDecls(news []*tsfront.Node) error {
	a.buses = map[*tsfront.Node]*Bus{}
	var declared []*Bus
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/events", "EventBus") {
			continue
		}
		at := a.where(expr)
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new EventBus(...) to a variable so its triggers and publishes can be traced", at)
		}
		args := arguments(expr)
		var providerArg, optionsArg *tsfront.Node
		if len(args) > 0 {
			providerArg = args[0]
		}
		if len(args) > 1 {
			optionsArg = args[1]
		}
		provider, err := stringLiteral(providerArg, at+": EventBus provider")
		if err != nil {
			return err
		}
		if provider != "aws" {
			return fmt.Errorf(`%s: EventBus provider must be "aws"`, at)
		}
		name, hasName, err := a.readStringOption(optionsArg, "name", at+": EventBus options")
		if err != nil {
			return err
		}
		if hasName {
			if err := assertBusName(name); err != nil {
				return fmt.Errorf("%s: %s", at, err.Error())
			}
		} else {
			name = "default"
		}
		for _, b := range declared {
			if b.Name == name {
				return fmt.Errorf(`%s: EventBus "%s" is also declared at %s:%d; declare each bus once and import it`, at, b.Name, b.File, b.Line)
			}
		}
		bus := &Bus{Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
		declared = append(declared, bus)
		a.buses[decl] = bus
	}
	return nil
}

// busOf follows identifiers (through plain `const x = other` copies) to a bus declaration.
func (a *Analyzer) busOf(n *tsfront.Node) *Bus {
	for depth := 0; n != nil && n.Type == "identifier" && depth < 8; depth++ {
		b := a.P.Reference(n)
		if b == nil || b.Decl == nil {
			return nil
		}
		if bus := a.buses[b.Decl]; bus != nil {
			return bus
		}
		if !variableKinds[b.Kind] {
			return nil
		}
		n = b.Init
	}
	return nil
}

func (a *Analyzer) useBus(model *Model, bus *Bus) {
	for _, b := range model.Buses {
		if b == bus {
			return
		}
	}
	model.Buses = append(model.Buses, bus)
}

func (a *Analyzer) triggerOf(model *Model, n *tsfront.Node, at string) (EventTrigger, error) {
	e := a.initOf(n, 0)
	var bus *Bus
	if isCall(e) {
		if callee := e.ChildByField("function"); callee != nil && callee.Type == "member_expression" && callee.ChildByField("property").Text() == "event" {
			bus = a.busOf(callee.ChildByField("object"))
		}
	}
	if bus == nil {
		got := "nothing"
		if n != nil {
			got = n.Text()
		}
		return EventTrigger{}, fmt.Errorf(`%s: an event trigger must be bus.event("type") on an EventBus variable declared in your project, got: %s`, at, got)
	}
	var first *tsfront.Node
	if args := arguments(e); len(args) > 0 {
		first = args[0]
	}
	arg := a.initOf(first, 0)
	trigger := EventTrigger{Bus: bus.Name}
	if arg != nil && arg.Type == "object" {
		typ, _, err := a.readStringOption(arg, "type", at+": event")
		if err != nil {
			return trigger, err
		}
		source, hasSource, err := a.readStringOption(arg, "source", at+": event")
		if err != nil {
			return trigger, err
		}
		if typ == "" {
			return trigger, fmt.Errorf("%s: an event needs a type", at)
		}
		trigger.Type, trigger.Source, trigger.HasSource = typ, source, hasSource
	} else {
		typ, err := secretString(arg, at+": event type")
		if err != nil {
			return trigger, err
		}
		trigger.Type = typ
	}
	if err := assertEventType(trigger.Type); err != nil {
		return trigger, fmt.Errorf("%s: %s", at, err.Error())
	}
	if trigger.HasSource {
		if err := assertEventSource(trigger.Source); err != nil {
			return trigger, fmt.Errorf("%s: %s", at, err.Error())
		}
	}
	a.useBus(model, bus)
	return trigger, nil
}

func (a *Analyzer) triggersOf(model *Model, n *tsfront.Node, at string) ([]EventTrigger, error) {
	e := a.initOf(n, 0)
	items := []*tsfront.Node{n}
	if e != nil && e.Type == "array" {
		var err error
		if items, err = a.arrayItems(e, at); err != nil {
			return nil, err
		}
	}
	var out []EventTrigger
	for _, item := range items {
		if item == nil && e != nil {
			return nil, fmt.Errorf(`%s: an event trigger must be bus.event("type") on an EventBus variable declared in your project, got: `, at)
		}
		t, err := a.triggerOf(model, item, at)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (a *Analyzer) readEventOption(model *Model, options *tsfront.Node, at string) ([]EventTrigger, error) {
	prop, err := a.namedProperty(options, "on")
	if err != nil || prop == nil {
		return nil, err
	}
	var value *tsfront.Node
	switch prop.Type {
	case "pair":
		value = prop.ChildByField("value")
	case "shorthand_property_identifier":
		if b := a.P.Reference(prop); b != nil && variableKinds[b.Kind] {
			value = b.Init
		}
	}
	return a.triggersOf(model, value, at)
}

func addEvents(fn *Function, events []EventTrigger) {
	for _, e := range events {
		found := false
		for _, existing := range fn.Events {
			if existing == e {
				found = true
			}
		}
		if !found {
			fn.Events = append(fn.Events, e)
		}
	}
}

func (a *Analyzer) isOnDecorator(dec *tsfront.Node) bool {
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
	return id != nil && id.Package == "@cloudgear/events" && id.Name == "on" && id.Kind == "FunctionDeclaration"
}

type eventMethod struct {
	node   *tsfront.Node
	label  string
	events []EventTrigger
}

// findEventMethods lists the methods with @on decorators, in project file order.
func (a *Analyzer) findEventMethods(model *Model) ([]eventMethod, error) {
	var found []eventMethod
	for _, f := range a.files {
		var methods []*tsfront.Node
		f.Root.Walk(func(n *tsfront.Node) bool {
			if n.Type == "method_definition" {
				methods = append(methods, n)
			}
			return true
		})
		for _, method := range methods {
			if !plainMethod(method) {
				continue
			}
			var decorators []*tsfront.Node
			for _, dec := range methodDecorators(method) {
				if a.isOnDecorator(dec) {
					decorators = append(decorators, dec)
				}
			}
			if len(decorators) == 0 {
				continue
			}
			if cls := method.Parent; cls != nil && cls.Parent != nil && cls.Parent.Type == "class" && cls.Parent.Parent != nil && cls.Parent.Parent.Type == "export_statement" {
				return nil, unsupported("@on in an anonymous default-exported class")
			}
			if method.Parent == nil || !isClassNode(method.Parent.Parent) {
				return nil, fmt.Errorf("%s: @on applies to a method of a class declaration", a.whereDecl(method))
			}
			var events []EventTrigger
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
				part, err := a.triggersOf(model, arg, a.where(dec)+": @on")
				if err != nil {
					return nil, err
				}
				events = append(events, part...)
			}
			found = append(found, eventMethod{node: method, label: memberNameOf(method), events: events})
		}
	}
	return found, nil
}

// noteBusCall records `bus.publish(...)` in a function's code.
func (a *Analyzer) noteBusCall(model *Model, call *tsfront.Node, t *tallies) {
	if !isCall(call) {
		return
	}
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" || callee.ChildByField("property").Text() != "publish" {
		return
	}
	bus := a.busOf(callee.ChildByField("object"))
	if bus == nil {
		return
	}
	a.useBus(model, bus)
	for _, p := range t.publishes {
		if p == bus.Name {
			return
		}
	}
	t.publishes = append(t.publishes, bus.Name)
}

// noteBusValue warns when a bus is used as a value: its publishes cannot be traced.
func (a *Analyzer) noteBusValue(n, decl *tsfront.Node, t *tallies) {
	bus := a.buses[decl]
	if bus == nil {
		return
	}
	if p := n.Parent; p != nil && p.Type == "member_expression" && p.ChildByField("object") == n {
		if member := p.ChildByField("property").Text(); member == "event" || member == "publish" {
			return
		}
	}
	t.warnings = append(t.warnings, fmt.Sprintf(`%s: EventBus "%s" is used as a value; publishes made through it are not traced, so call bus.publish on the variable`, a.where(n), bus.Name))
}

func sortedPublishes(names []string) []string {
	out := append([]string{}, names...)
	sort.SliceStable(out, func(i, j int) bool { return utf16Less(out[i], out[j]) })
	return out
}
