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

// readNetworkOption reads `network: vpc` where vpc is a `new Network(...)`: the function options it stands for.
func (a *Analyzer) readNetworkOption(options *tsfront.Node, at string) ([]Option, error) {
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
	if provider != "aws" {
		return nil, fmt.Errorf(`%s provider must be "aws"`, here)
	}
	if err := a.checkNetworkKeys(netOptions, here); err != nil {
		return nil, err
	}
	vpc, hasVPC, err := a.readStringOption(netOptions, "vpc", here+" options")
	if err != nil {
		return nil, err
	}
	subnets, hasSubnets, err := a.readStringArrayOption(netOptions, "subnets", here+" options")
	if err != nil {
		return nil, err
	}
	groups, hasGroups, err := a.readStringArrayOption(netOptions, "securityGroups", here+" options")
	if err != nil {
		return nil, err
	}
	var problem error
	switch {
	case hasVPC && !vpcID.MatchString(vpc):
		problem = fmt.Errorf(`Invalid VPC id "%s"; expected an id such as "vpc-0123456789abcdef0"`, vpc)
	case !hasVPC && (hasSubnets || hasGroups):
		problem = fmt.Errorf("subnets and securityGroups need a vpc; omit all three to use the default VPC")
	}
	if problem == nil {
		problem = assertIDs("subnets", subnets, hasSubnets, subnetRe, 16)
	}
	if problem == nil {
		problem = assertIDs("securityGroups", groups, hasGroups, securityRe, 5)
	}
	if problem != nil {
		return nil, fmt.Errorf("%s: %s", here, problem.Error())
	}
	out := []Option{{"vpc", "default"}}
	if hasVPC {
		out[0].Value = vpc
	}
	if hasSubnets {
		out = append(out, Option{"subnets", strings.Join(subnets, ",")})
	}
	if hasGroups {
		out = append(out, Option{"security_groups", strings.Join(groups, ",")})
	}
	return out, nil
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

func (a *Analyzer) readCacheAndInstanceDecls(model *Model, news []*tsfront.Node) error {
	a.caches = map[*tsfront.Node]*Cache{}
	var declared []*Cache
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/cache", "Cache") {
			continue
		}
		at := a.where(expr)
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new Cache(...) to a variable so the functions that use it can be traced", at)
		}
		at, name, options, err := a.declaration(expr, "Cache", "aws", []string{"engine", "size", "network", "allowDestroy"})
		if err != nil {
			return err
		}
		where := at + ": Cache options"
		engine, hasEngine, err := a.readStringOption(options, "engine", where)
		if err != nil {
			return err
		}
		size, hasSize, err := a.readStringOption(options, "size", where)
		if err != nil {
			return err
		}
		allow, _, err := a.readBooleanOption(options, "allowDestroy", where)
		if err != nil {
			return err
		}
		network, err := a.readNetworkOption(options, at)
		if err != nil {
			return err
		}
		if !cacheName.MatchString(name) {
			return wrapAt(at, fmt.Errorf(`Invalid cache name "%s"; start with a letter and use up to 39 letters, digits, "_" or "-"`, name))
		}
		if hasEngine && engine != "valkey" && engine != "redis" && engine != "memcached" {
			return wrapAt(at, fmt.Errorf(`Unsupported cache engine "%s" (supported: valkey, redis, memcached)`, engine))
		}
		if hasSize && size != "micro" && size != "small" && size != "medium" {
			return wrapAt(at, fmt.Errorf(`Unsupported cache size "%s" (supported: micro, small, medium)`, size))
		}
		for _, c := range declared {
			if c.Name == name {
				return fmt.Errorf(`%s: Cache "%s" is also declared at %s:%d; declare each cache once`, at, name, c.File, c.Line)
			}
		}
		if len(network) == 0 {
			network = []Option{{"vpc", "default"}}
		}
		c := &Cache{Name: name, File: a.rel(expr.File.Path), Line: expr.Line(), Network: network, AllowDestroy: allow}
		if hasEngine {
			c.Engine = engine
		}
		if hasSize {
			c.Size = size
		}
		declared = append(declared, c)
		a.caches[decl] = c
		model.Caches = append(model.Caches, c)
	}
	instances := map[string]*Instance{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/instance", "Instance") {
			continue
		}
		at, name, options, err := a.declaration(expr, "Instance", "aws", []string{"size", "image", "diskGb", "keyName", "profile", "userData", "network", "allowDestroy"})
		if err != nil {
			return err
		}
		where := at + ": Instance options"
		in := &Instance{Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
		var hasSize, hasImage bool
		if in.Size, hasSize, err = a.readStringOption(options, "size", where); err != nil {
			return err
		}
		if in.Image, hasImage, err = a.readStringOption(options, "image", where); err != nil {
			return err
		}
		diskText, disk, hasDisk, err := a.readNumberOption(options, "diskGb", where)
		if err != nil {
			return err
		}
		if in.KeyName, in.HasKeyName, err = a.readStringOption(options, "keyName", where); err != nil {
			return err
		}
		if in.Profile, in.HasProfile, err = a.readStringOption(options, "profile", where); err != nil {
			return err
		}
		if in.UserData, in.HasUserData, err = a.readStringOption(options, "userData", where); err != nil {
			return err
		}
		if in.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where); err != nil {
			return err
		}
		network, err := a.readNetworkOption(options, at)
		if err != nil {
			return err
		}
		switch {
		case !instName.MatchString(name):
			err = fmt.Errorf(`Invalid instance name "%s"; use 1-128 letters, digits, spaces, ".", "_" or "-"`, name)
		case hasSize && in.Size != "micro" && in.Size != "small" && in.Size != "medium":
			err = fmt.Errorf(`Unsupported instance size "%s" (supported: micro, small, medium)`, in.Size)
		case hasImage && !amiRe.MatchString(in.Image):
			err = fmt.Errorf(`Invalid image "%s"; expected an AMI id such as "ami-0123456789abcdef0"`, in.Image)
		case hasDisk && (disk != float64(int64(disk)) || disk < 1 || disk > 16384):
			err = fmt.Errorf("diskGb must be a whole number from 1 to 16384; got %s", diskText)
		case in.HasKeyName && !keyNameRe.MatchString(in.KeyName):
			err = fmt.Errorf(`Invalid keyName "%s"`, in.KeyName)
		case in.HasProfile && !profileRe.MatchString(in.Profile):
			err = fmt.Errorf(`Invalid profile "%s"`, in.Profile)
		case in.HasUserData && len(in.UserData) > 16384:
			err = fmt.Errorf("userData is over 16384 bytes")
		}
		if err != nil {
			return wrapAt(at, err)
		}
		if earlier := instances[name]; earlier != nil {
			return fmt.Errorf(`%s: Instance "%s" is also declared at %s:%d; declare each instance once`, at, name, earlier.File, earlier.Line)
		}
		if hasDisk {
			in.DiskGB = diskText
		}
		if len(network) == 0 {
			network = []Option{{"vpc", "default"}}
		}
		in.Network = network
		instances[name] = in
		model.Instances = append(model.Instances, in)
	}
	return nil
}
