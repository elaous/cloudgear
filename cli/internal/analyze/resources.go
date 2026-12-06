package analyze

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// Database is a declared database: a Neon project, or on aws an RDS for PostgreSQL instance.
type Database struct {
	Name, File   string
	Line         int
	Provider     string
	Region       string
	HasRegion    bool
	Postgres     string
	Size         string
	Network      []Option
	AllowDestroy bool
}

// Registry is a declared image repository.
type Registry struct {
	Name, File                string
	Line                      int
	ScanOnPush, ImmutableTags string // "true", "false" or "" when unset
	KeepUntaggedDays          string // "off", a number, or "" when unset
	AllowDestroy              bool
}

// Stream is a declared Kinesis stream.
type Stream struct {
	Name, File     string
	Line           int
	Mode           string
	Shards         string
	RetentionHours string
	AllowDestroy   bool
}

var (
	databaseName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}[A-Za-z0-9]$|^[A-Za-z0-9]$`)
	rdsName      = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	neonRegion   = regexp.MustCompile(`^(aws|azure)-[a-z0-9]+(-[a-z0-9]+)+$`)
	repository   = regexp.MustCompile(`^(?:[a-z0-9]+(?:[._-][a-z0-9]+)*/)*[a-z0-9]+(?:[._-][a-z0-9]+)*$`)
	streamName   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

// unwrapLiteral strips parentheses, assertions and `!`.
func unwrapLiteral(n *tsfront.Node) *tsfront.Node {
	for n != nil {
		switch n.Type {
		case "parenthesized_expression", "as_expression", "non_null_expression", "satisfies_expression":
			inner := n.Unwrap1()
			if inner == nil {
				return n
			}
			n = inner
		default:
			return n
		}
	}
	return n
}

// optionValue is the literal value of options.name, or nil; spreads before it and non-literal members are errors.
func (a *Analyzer) optionValue(options *tsfront.Node, name, at string) (*tsfront.Node, error) {
	if options == nil {
		return nil, nil
	}
	if options.Type != "object" {
		return nil, fmt.Errorf("%s must be an object literal", at)
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if key != name {
			continue
		}
		var value *tsfront.Node
		if prop.Type == "pair" {
			value = prop.ChildByField("value")
		}
		if value == nil {
			return nil, fmt.Errorf("%s: %s must be a literal", at, name)
		}
		return unwrapLiteral(value), nil
	}
	return nil, nil
}

// readNumberOption reads a number literal as JavaScript would print it; forms the port cannot print exactly are declined.
func (a *Analyzer) readNumberOption(options *tsfront.Node, name, at string) (text string, value float64, ok bool, err error) {
	n, err := a.optionValue(options, name, at)
	if err != nil || n == nil {
		return "", 0, false, err
	}
	if n.Type != "number" {
		return "", 0, false, fmt.Errorf("%s: %s must be a number literal, got: %s", at, name, n.Text())
	}
	f, plain := jsonx.LiteralValue(n.Text())
	if !plain {
		return "", 0, false, unsupported("a number written in another form")
	}
	return jsonx.FormatFloat(f), f, true, nil
}

func (a *Analyzer) readBooleanOption(options *tsfront.Node, name, at string) (value, ok bool, err error) {
	n, err := a.optionValue(options, name, at)
	if err != nil || n == nil {
		return false, false, err
	}
	switch n.Type {
	case "true":
		return true, true, nil
	case "false":
		return false, true, nil
	}
	return false, false, fmt.Errorf("%s: %s must be true or false, got: %s", at, name, n.Text())
}

// checkOptionKeys rejects an option the declaration does not take.
func (a *Analyzer) checkOptionKeys(options *tsfront.Node, kind, at string, supported []string) error {
	if options == nil || options.Type != "object" {
		return nil
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" || prop.Type == "spread_element" {
			continue
		}
		key, computed := propName(prop)
		if computed {
			return fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		hasKey := prop.Type == "pair" || prop.Type == "shorthand_property_identifier" || (prop.Type == "method_definition" && !prop.HasChildOfType("get") && !prop.HasChildOfType("set"))
		if !hasKey {
			continue
		}
		known := false
		for _, s := range supported {
			if s == key {
				known = true
			}
		}
		if !known {
			if kind == "" {
				return fmt.Errorf(`%s: unknown option "%s" (supported: %s)`, at, key, strings.Join(supported, ", "))
			}
			return fmt.Errorf(`%s: unknown %s option "%s" (supported: %s)`, at, kind, key, strings.Join(supported, ", "))
		}
	}
	return nil
}

// declaration reads the common head of a `new Kind(provider, name, options)`.
func (a *Analyzer) declaration(expr *tsfront.Node, kind, provider string, supported []string) (at, name string, options *tsfront.Node, err error) {
	at = a.where(expr)
	args := arguments(expr)
	var providerArg, nameArg *tsfront.Node
	if len(args) > 0 {
		providerArg = args[0]
	}
	if len(args) > 1 {
		nameArg = args[1]
	}
	if len(args) > 2 {
		options = args[2]
	}
	got, err := stringLiteral(providerArg, at+": "+kind+" provider")
	if err != nil {
		return
	}
	if got != provider {
		err = fmt.Errorf(`%s: %s provider must be "%s"`, at, kind, provider)
		return
	}
	if name, err = a.ConfigString(nameArg, at+": "+kind+" name"); err != nil {
		return
	}
	err = a.checkOptionKeys(options, kind, at, supported)
	return
}

func wrapAt(at string, err error) error {
	if _, ok := err.(*Unsupported); ok {
		return err
	}
	return fmt.Errorf("%s: %s", at, err.Error())
}

func (a *Analyzer) readResourceDecls(model *Model, news []*tsfront.Node) error {
	databases := map[string]*Database{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/database", "Database") {
			continue
		}
		provider, supported := "neon", []string{"region", "postgres", "allowDestroy"}
		if args := arguments(expr); len(args) > 0 {
			if got, err := stringLiteral(args[0], a.where(expr)+": Database provider"); err == nil {
				switch got {
				case "aws":
					provider, supported = "aws", []string{"postgres", "size", "network", "allowDestroy"}
				case "neon":
				default:
					return fmt.Errorf(`%s: Database provider must be "neon" or "aws"`, a.where(expr))
				}
			}
		}
		at, name, options, err := a.declaration(expr, "Database", provider, supported)
		if err != nil {
			return err
		}
		where := at + ": Database options"
		region, hasRegion, err := a.readStringOption(options, "region", where)
		if err != nil {
			return err
		}
		pgText, pg, hasPg, err := a.readNumberOption(options, "postgres", where)
		if err != nil {
			return err
		}
		allow, _, err := a.readBooleanOption(options, "allowDestroy", where)
		if err != nil {
			return err
		}
		var size string
		var network []Option
		if provider == "aws" {
			var hasSize bool
			if size, hasSize, err = a.readStringOption(options, "size", where); err != nil {
				return err
			}
			if hasSize && size != "micro" && size != "small" && size != "medium" {
				return wrapAt(at, fmt.Errorf(`Unsupported database size "%s" (supported: micro, small, medium)`, size))
			}
			if network, err = a.readNetworkOption(options, at); err != nil {
				return err
			}
			if len(network) == 0 {
				network = []Option{{"vpc", "default"}}
			}
			if len(name) > 40 || !rdsName.MatchString(name) {
				return wrapAt(at, fmt.Errorf(`Invalid database name "%s"; start with a lower case letter and use up to 40 lower case letters, digits or single "-"`, name))
			}
		} else if !databaseName.MatchString(name) {
			return wrapAt(at, fmt.Errorf(`Invalid database name "%s"; use 1-64 letters, digits, spaces, ".", "_" or "-"`, name))
		}
		if hasRegion && !neonRegion.MatchString(region) {
			return wrapAt(at, fmt.Errorf(`Invalid Neon region "%s"; expected an id such as "aws-us-east-1"`, region))
		}
		if hasPg && pg != 14 && pg != 15 && pg != 16 && pg != 17 {
			return wrapAt(at, fmt.Errorf("Unsupported Postgres version %s (supported: 14, 15, 16, 17)", pgText))
		}
		if d := databases[name]; d != nil {
			return fmt.Errorf(`%s: Database "%s" is also declared at %s:%d; declare each database once`, at, name, d.File, d.Line)
		}
		db := &Database{Name: name, File: a.rel(expr.File.Path), Line: expr.Line(), Provider: provider, Region: region, HasRegion: hasRegion, Size: size, Network: network, AllowDestroy: allow}
		if hasPg {
			db.Postgres = pgText
		}
		databases[name] = db
		model.Databases = append(model.Databases, db)
	}
	registries := map[string]*Registry{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/registry", "Registry") {
			continue
		}
		at, name, options, err := a.declaration(expr, "Registry", "aws", []string{"scanOnPush", "immutableTags", "keepUntaggedDays", "allowDestroy"})
		if err != nil {
			return err
		}
		where := at + ": Registry options"
		reg := &Registry{Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
		if v, ok, err := a.readBooleanOption(options, "scanOnPush", where); err != nil {
			return err
		} else if ok {
			reg.ScanOnPush = strconv.FormatBool(v)
		}
		if v, ok, err := a.readBooleanOption(options, "immutableTags", where); err != nil {
			return err
		} else if ok {
			reg.ImmutableTags = strconv.FormatBool(v)
		}
		reg.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where)
		if err != nil {
			return err
		}
		daysNode, err := a.optionValue(options, "keepUntaggedDays", where)
		if err != nil {
			return err
		}
		var days float64
		hasDays := false
		if daysNode != nil && daysNode.Type == "false" {
			reg.KeepUntaggedDays, hasDays = "off", false
		} else {
			text, f, ok, err := a.readNumberOption(options, "keepUntaggedDays", where)
			if err != nil {
				return err
			}
			if ok {
				reg.KeepUntaggedDays, days, hasDays = text, f, true
			}
		}
		if len(name) < 2 || len(name) > 256 || !repository.MatchString(name) {
			return wrapAt(at, fmt.Errorf(`Invalid repository name "%s"; use 2-256 lowercase letters, digits, ".", "_", "-" and "/" between words`, name))
		}
		if hasDays && (days != float64(int64(days)) || days < 1 || days > 365) {
			return wrapAt(at, fmt.Errorf("keepUntaggedDays must be a whole number from 1 to 365, or false; got %s", reg.KeepUntaggedDays))
		}
		if r := registries[name]; r != nil {
			return fmt.Errorf(`%s: Registry "%s" is also declared at %s:%d; declare each repository once`, at, name, r.File, r.Line)
		}
		registries[name] = reg
		model.Registries = append(model.Registries, reg)
	}
	streams := map[string]*Stream{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/stream", "Stream") {
			continue
		}
		at, name, options, err := a.declaration(expr, "Stream", "aws", []string{"mode", "shards", "retentionHours", "allowDestroy"})
		if err != nil {
			return err
		}
		where := at + ": Stream options"
		mode, hasMode, err := a.readStringOption(options, "mode", where)
		if err != nil {
			return err
		}
		shardsText, shards, hasShards, err := a.readNumberOption(options, "shards", where)
		if err != nil {
			return err
		}
		hoursText, hours, hasHours, err := a.readNumberOption(options, "retentionHours", where)
		if err != nil {
			return err
		}
		allow, _, err := a.readBooleanOption(options, "allowDestroy", where)
		if err != nil {
			return err
		}
		if !streamName.MatchString(name) {
			return wrapAt(at, fmt.Errorf(`Invalid stream name "%s"; use 1-128 letters, digits, ".", "_" or "-"`, name))
		}
		if hasMode && mode != "provisioned" && mode != "on-demand" {
			return wrapAt(at, fmt.Errorf(`Unsupported stream mode "%s" (supported: provisioned, on-demand)`, mode))
		}
		if hasShards {
			if shards != float64(int64(shards)) || shards < 1 || shards > 10000 {
				return wrapAt(at, fmt.Errorf("shards must be a whole number from 1 to 10000; got %s", shardsText))
			}
			if mode == "on-demand" {
				return wrapAt(at, fmt.Errorf("shards only applies to provisioned mode"))
			}
		}
		if hasHours && (hours != float64(int64(hours)) || hours < 24 || hours > 8760) {
			return wrapAt(at, fmt.Errorf("retentionHours must be a whole number from 24 to 8760; got %s", hoursText))
		}
		if s := streams[name]; s != nil {
			return fmt.Errorf(`%s: Stream "%s" is also declared at %s:%d; declare each stream once`, at, name, s.File, s.Line)
		}
		st := &Stream{Name: name, File: a.rel(expr.File.Path), Line: expr.Line(), AllowDestroy: allow}
		if hasMode {
			st.Mode = mode
		}
		if hasShards {
			st.Shards = shardsText
		}
		if hasHours {
			st.RetentionHours = hoursText
		}
		streams[name] = st
		model.Streams = append(model.Streams, st)
	}
	return nil
}
