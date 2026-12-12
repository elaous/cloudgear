package analyze

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Cache is a declared ElastiCache cluster; its network is never empty.
type Cache struct {
	Name, File   string
	Line         int
	Engine, Size string
	Network      []Option
	AllowDestroy bool
}

// Instance is a declared EC2 instance.
type Instance struct {
	Name, File                                      string
	Line                                            int
	Size, Image, DiskGB, KeyName, Profile, UserData string
	HasKeyName, HasProfile, HasUserData             bool
	Network                                         []Option
	AllowDestroy                                    bool
}

var (
	vpcID      = regexp.MustCompile(`^vpc-[0-9a-f]{8,17}$`)
	subnetRe   = regexp.MustCompile(`^subnet-[0-9a-f]{8,17}$`)
	securityRe = regexp.MustCompile(`^sg-[0-9a-f]{8,17}$`)
	cacheName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,38}$`)
	instName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,127}$`)
	amiRe      = regexp.MustCompile(`^ami-[0-9a-f]{8,17}$`)
	keyNameRe  = regexp.MustCompile(`^[\x20-\x7E]{1,255}$`)
	profileRe  = regexp.MustCompile(`^[A-Za-z0-9_+=,.@-]{1,128}$`)
)

var networkKeys = []string{"vpc", "subnets", "security_groups"}

func assertIDs(label string, ids []string, has bool, pattern *regexp.Regexp, max int) error {
	if !has {
		return nil
	}
	if len(ids) == 0 {
		return fmt.Errorf("%s must not be empty; omit it to use the default", label)
	}
	if len(ids) > max {
		return fmt.Errorf("%s accepts at most %d ids; got %d", label, max, len(ids))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !pattern.MatchString(id) {
			return fmt.Errorf(`Invalid %s id "%s"`, strings.TrimSuffix(label, "s"), id)
		}
	}
	for _, id := range ids {
		if seen[id] {
			return fmt.Errorf("%s lists an id twice", label)
		}
		seen[id] = true
	}
	return nil
}

// readStringArrayOption reads an array of config strings.
func (a *Analyzer) readStringArrayOption(options *tsfront.Node, name, at string) ([]string, bool, error) {
	v, err := a.optionValue(options, name, at)
	if err != nil || v == nil {
		return nil, false, err
	}
	if v.Type != "array" {
		return nil, false, fmt.Errorf("%s: %s must be an array of strings", at, name)
	}
	items, err := a.arrayItems(v, at)
	if err != nil {
		return nil, false, err
	}
	var out []string
	for _, item := range items {
		if item == nil {
			return nil, false, fmt.Errorf("%s: %s must be a string literal or an environment variable, got: ", at, name)
		}
		s, err := a.ConfigString(item, fmt.Sprintf("%s: %s", at, name))
		if err != nil {
			return nil, false, err
		}
		out = append(out, s)
	}
	return out, true, nil
}

// OptionalStrings is a list of strings and whether it was given.
type OptionalStrings struct {
	Values []string
	Set    bool
}

// NetworkDecl is a Network declaration as written.
type NetworkDecl struct {
	// At prefixes its messages: the location and "Network".
	At                      string
	Provider                string
	VPC                     OptionalString
	Subnets, SecurityGroups OptionalStrings
}

func (d *NetworkDecl) validate() ([]Option, error) {
	if d.Provider != "aws" {
		return nil, fmt.Errorf(`%s provider must be "aws"`, d.At)
	}
	var problem error
	switch {
	case d.VPC.Set && !vpcID.MatchString(d.VPC.Value):
		problem = fmt.Errorf(`Invalid VPC id "%s"; expected an id such as "vpc-0123456789abcdef0"`, d.VPC.Value)
	case !d.VPC.Set && (d.Subnets.Set || d.SecurityGroups.Set):
		problem = fmt.Errorf("subnets and securityGroups need a vpc; omit all three to use the default VPC")
	}
	if problem == nil {
		problem = assertIDs("subnets", d.Subnets.Values, d.Subnets.Set, subnetRe, 16)
	}
	if problem == nil {
		problem = assertIDs("securityGroups", d.SecurityGroups.Values, d.SecurityGroups.Set, securityRe, 5)
	}
	if problem != nil {
		return nil, fmt.Errorf("%s: %s", d.At, problem.Error())
	}
	out := []Option{{"vpc", "default"}}
	if d.VPC.Set {
		out[0].Value = d.VPC.Value
	}
	if d.Subnets.Set {
		out = append(out, Option{"subnets", strings.Join(d.Subnets.Values, ",")})
	}
	if d.SecurityGroups.Set {
		out = append(out, Option{"security_groups", strings.Join(d.SecurityGroups.Values, ",")})
	}
	return out, nil
}

// readNetworkDecl reads `network: vpc` where vpc is a `new Network(...)`; nil when there is no network option.
func (a *Analyzer) readNetworkDecl(options *tsfront.Node, at string) (*NetworkDecl, error) {
	prop, err := a.namedProperty(options, "network")
	if err != nil || prop == nil {
		return nil, err
	}
	var expr *tsfront.Node
	switch prop.Type {
	case "pair":
		expr = unwrapLiteral(prop.ChildByField("value"))
	case "shorthand_property_identifier":
		expr = prop
	}
	if expr != nil && (expr.Type == "identifier" || expr.Type == "shorthand_property_identifier") {
		var init *tsfront.Node
		if b := a.P.Reference(expr); b != nil && b.Kind == "const" && b.Init != nil {
			init = unwrapLiteral(b.Init)
		}
		expr = init
	}
	if expr == nil || expr.Type != "new_expression" || !isClassNew(a.P, expr, "@cloudgear/network", "Network") {
		return nil, fmt.Errorf(`%s: network must be a Network declared in your project (const vpc = new Network("aws", { vpc: "vpc-..." }))`, at)
	}
	here := a.where(expr) + ": Network"
	args := arguments(expr)
	var providerArg, netOptions *tsfront.Node
	if len(args) > 0 {
		providerArg = args[0]
	}
	if len(args) > 1 {
		netOptions = args[1]
	}
	provider, err := stringLiteral(providerArg, here+" provider")
	if err != nil {
		return nil, err
	}
	if err := a.checkNetworkKeys(netOptions, here); err != nil {
		return nil, err
	}
	d := &NetworkDecl{At: here, Provider: provider}
	vpc, hasVPC, err := a.readStringOption(netOptions, "vpc", here+" options")
	if err != nil {
		return nil, err
	}
	d.VPC = OptionalString{Value: vpc, Set: hasVPC}
	subnets, hasSubnets, err := a.readStringArrayOption(netOptions, "subnets", here+" options")
	if err != nil {
		return nil, err
	}
	d.Subnets = OptionalStrings{Values: subnets, Set: hasSubnets}
	groups, hasGroups, err := a.readStringArrayOption(netOptions, "securityGroups", here+" options")
	if err != nil {
		return nil, err
	}
	d.SecurityGroups = OptionalStrings{Values: groups, Set: hasGroups}
	return d, nil
}

// readNetworkOption reads `network: vpc` into the function options it stands for.
func (a *Analyzer) readNetworkOption(options *tsfront.Node, at string) ([]Option, error) {
	d, err := a.readNetworkDecl(options, at)
	if err != nil || d == nil {
		return nil, err
	}
	return d.validate()
}

func (a *Analyzer) checkNetworkKeys(options *tsfront.Node, here string) error {
	return a.checkOptionKeys(options, "", here, []string{"vpc", "subnets", "securityGroups"})
}

func lookup(options []Option, key string) (string, bool) {
	for _, o := range options {
		if o.Key == key {
			return o.Value, true
		}
	}
	return "", false
}

// mergeNetwork is mergeNetwork in the TypeScript: network settings may not repeat functionOptions.
func mergeNetwork(options, network []Option, at string) ([]Option, error) {
	if len(network) == 0 {
		return options, nil
	}
	for _, n := range network {
		if _, ok := lookup(options, n.Key); ok {
			return nil, fmt.Errorf("%s: give the network option or functionOptions.%s, not both", at, n.Key)
		}
	}
	return append(append([]Option{}, options...), network...), nil
}

// CacheDecl is a Cache declaration as written.
type CacheDecl struct {
	At, Name     string
	Engine, Size OptionalString
	Network      *NetworkDecl
	AllowDestroy bool
	File         string
	Line         int
}

func (d *CacheDecl) validate(model *Model) (*Cache, error) {
	network, err := d.Network.options()
	if err != nil {
		return nil, err
	}
	if !cacheName.MatchString(d.Name) {
		return nil, wrapAt(d.At, fmt.Errorf(`Invalid cache name "%s"; start with a letter and use up to 39 letters, digits, "_" or "-"`, d.Name))
	}
	if d.Engine.Set && d.Engine.Value != "valkey" && d.Engine.Value != "redis" && d.Engine.Value != "memcached" {
		return nil, wrapAt(d.At, fmt.Errorf(`Unsupported cache engine "%s" (supported: valkey, redis, memcached)`, d.Engine.Value))
	}
	if d.Size.Set && d.Size.Value != "micro" && d.Size.Value != "small" && d.Size.Value != "medium" {
		return nil, wrapAt(d.At, fmt.Errorf(`Unsupported cache size "%s" (supported: micro, small, medium)`, d.Size.Value))
	}
	for _, c := range model.Caches {
		if c.Name == d.Name {
			return nil, fmt.Errorf(`%s: Cache "%s" is also declared at %s:%d; declare each cache once`, d.At, d.Name, c.File, c.Line)
		}
	}
	return &Cache{Name: d.Name, File: d.File, Line: d.Line, Engine: d.Engine.Value, Size: d.Size.Value, Network: network, AllowDestroy: d.AllowDestroy}, nil
}

// options are the function options a declared network stands for: the default VPC when there is none.
func (d *NetworkDecl) options() ([]Option, error) {
	if d == nil {
		return []Option{{"vpc", "default"}}, nil
	}
	return d.validate()
}

// InstanceDecl is an Instance declaration as written.
type InstanceDecl struct {
	At, Name                      string
	Size, Image, KeyName, Profile OptionalString
	UserData                      OptionalString
	DiskGB                        OptionalNumber
	Network                       *NetworkDecl
	AllowDestroy                  bool
	File                          string
	Line                          int
}

// OptionalNumber is a number option as written, with its text, and whether it was given.
type OptionalNumber struct {
	Text  string
	Value float64
	Set   bool
}

func (d *InstanceDecl) validate(model *Model) (*Instance, error) {
	network, err := d.Network.options()
	if err != nil {
		return nil, err
	}
	switch {
	case !instName.MatchString(d.Name):
		err = fmt.Errorf(`Invalid instance name "%s"; use 1-128 letters, digits, spaces, ".", "_" or "-"`, d.Name)
	case d.Size.Set && d.Size.Value != "micro" && d.Size.Value != "small" && d.Size.Value != "medium":
		err = fmt.Errorf(`Unsupported instance size "%s" (supported: micro, small, medium)`, d.Size.Value)
	case d.Image.Set && !amiRe.MatchString(d.Image.Value):
		err = fmt.Errorf(`Invalid image "%s"; expected an AMI id such as "ami-0123456789abcdef0"`, d.Image.Value)
	case d.DiskGB.Set && (d.DiskGB.Value != float64(int64(d.DiskGB.Value)) || d.DiskGB.Value < 1 || d.DiskGB.Value > 16384):
		err = fmt.Errorf("diskGb must be a whole number from 1 to 16384; got %s", d.DiskGB.Text)
	case d.KeyName.Set && !keyNameRe.MatchString(d.KeyName.Value):
		err = fmt.Errorf(`Invalid keyName "%s"`, d.KeyName.Value)
	case d.Profile.Set && !profileRe.MatchString(d.Profile.Value):
		err = fmt.Errorf(`Invalid profile "%s"`, d.Profile.Value)
	case d.UserData.Set && len(d.UserData.Value) > 16384:
		err = fmt.Errorf("userData is over 16384 bytes")
	}
	if err != nil {
		return nil, wrapAt(d.At, err)
	}
	for _, earlier := range model.Instances {
		if earlier.Name == d.Name {
			return nil, fmt.Errorf(`%s: Instance "%s" is also declared at %s:%d; declare each instance once`, d.At, d.Name, earlier.File, earlier.Line)
		}
	}
	in := &Instance{
		Name: d.Name, File: d.File, Line: d.Line,
		Size: d.Size.Value, Image: d.Image.Value, KeyName: d.KeyName.Value, Profile: d.Profile.Value, UserData: d.UserData.Value,
		HasKeyName: d.KeyName.Set, HasProfile: d.Profile.Set, HasUserData: d.UserData.Set,
		Network: network, AllowDestroy: d.AllowDestroy,
	}
	if d.DiskGB.Set {
		in.DiskGB = d.DiskGB.Text
	}
	return in, nil
}

// readCacheDecl reads one `new Cache(...)`, which must be assigned to a variable so its use can be traced.
func (a *Analyzer) readCacheDecl(expr *tsfront.Node) (*CacheDecl, error) {
	at := a.where(expr)
	decl := expr.Parent
	if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
		return nil, fmt.Errorf("%s: assign new Cache(...) to a variable so the functions that use it can be traced", at)
	}
	at, name, options, err := a.declaration(expr, "Cache", "aws", []string{"engine", "size", "network", "allowDestroy"})
	if err != nil {
		return nil, err
	}
	where := at + ": Cache options"
	d := &CacheDecl{At: at, Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
	engine, hasEngine, err := a.readStringOption(options, "engine", where)
	if err != nil {
		return nil, err
	}
	d.Engine = OptionalString{Value: engine, Set: hasEngine}
	size, hasSize, err := a.readStringOption(options, "size", where)
	if err != nil {
		return nil, err
	}
	d.Size = OptionalString{Value: size, Set: hasSize}
	if d.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where); err != nil {
		return nil, err
	}
	if d.Network, err = a.readNetworkDecl(options, at); err != nil {
		return nil, err
	}
	return d, nil
}

// readInstanceDecl reads one `new Instance(...)`.
func (a *Analyzer) readInstanceDecl(expr *tsfront.Node) (*InstanceDecl, error) {
	at, name, options, err := a.declaration(expr, "Instance", "aws", []string{"size", "image", "diskGb", "keyName", "profile", "userData", "network", "allowDestroy"})
	if err != nil {
		return nil, err
	}
	where := at + ": Instance options"
	d := &InstanceDecl{At: at, Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
	for _, field := range []struct {
		name string
		into *OptionalString
	}{{"size", &d.Size}, {"image", &d.Image}} {
		value, set, err := a.readStringOption(options, field.name, where)
		if err != nil {
			return nil, err
		}
		*field.into = OptionalString{Value: value, Set: set}
	}
	text, value, set, err := a.readNumberOption(options, "diskGb", where)
	if err != nil {
		return nil, err
	}
	d.DiskGB = OptionalNumber{Text: text, Value: value, Set: set}
	for _, field := range []struct {
		name string
		into *OptionalString
	}{{"keyName", &d.KeyName}, {"profile", &d.Profile}, {"userData", &d.UserData}} {
		value, set, err := a.readStringOption(options, field.name, where)
		if err != nil {
			return nil, err
		}
		*field.into = OptionalString{Value: value, Set: set}
	}
	if d.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where); err != nil {
		return nil, err
	}
	if d.Network, err = a.readNetworkDecl(options, at); err != nil {
		return nil, err
	}
	return d, nil
}

func (a *Analyzer) readCacheAndInstanceDecls(model *Model, news []*tsfront.Node) error {
	a.caches = map[*tsfront.Node]*Cache{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/cache", "Cache") {
			continue
		}
		d, err := a.readCacheDecl(expr)
		if err != nil {
			return err
		}
		cache, err := d.validate(model)
		if err != nil {
			return err
		}
		a.caches[expr.Parent] = cache
		model.Caches = append(model.Caches, cache)
	}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/instance", "Instance") {
			continue
		}
		d, err := a.readInstanceDecl(expr)
		if err != nil {
			return err
		}
		instance, err := d.validate(model)
		if err != nil {
			return err
		}
		model.Instances = append(model.Instances, instance)
	}
	return nil
}
