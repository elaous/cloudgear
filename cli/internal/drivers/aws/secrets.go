package aws

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
)

type secretContext struct{ Account, Region string }

type statement struct {
	Effect    string   `json:"Effect"`
	Action    []string `json:"Action"`
	Resource  any      `json:"Resource"`
	Condition any      `json:"Condition,omitempty"`
}

var (
	kmsID    = regexp.MustCompile(`(?i)^(mrk-)?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$|^mrk-[0-9a-f]{32}$`)
	kmsAlias = regexp.MustCompile(`:alias/`)
)

func keyArn(key, region, account string) (string, error) {
	if strings.HasPrefix(key, "arn:") {
		if kmsAlias.MatchString(key) {
			return "", fmt.Errorf(`kmsKey "%s" must be a key id or ARN; an alias cannot be scoped in IAM`, key)
		}
		return key, nil
	}
	if kmsID.MatchString(key) {
		return fmt.Sprintf("arn:aws:kms:%s:%s:key/%s", region, account, key), nil
	}
	return "", fmt.Errorf(`kmsKey "%s" must be a key id or ARN; an alias cannot be scoped in IAM`, key)
}

// actionResources maps actions, in first-use order, to the resources they apply to.
type actionResources struct {
	order     []string
	resources map[string]map[string]bool
}

func (a *actionResources) add(action, resource string) {
	if a.resources == nil {
		a.resources = map[string]map[string]bool{}
	}
	if a.resources[action] == nil {
		a.resources[action] = map[string]bool{}
		a.order = append(a.order, action)
	}
	a.resources[action][resource] = true
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (a *actionResources) statements() []statement {
	type group struct{ actions, resources []string }
	var order []string
	groups := map[string]*group{}
	for _, action := range a.order {
		resources := sortedKeys(a.resources[action])
		key := strings.Join(resources, "\x00")
		g := groups[key]
		if g == nil {
			g = &group{resources: resources}
			groups[key] = g
			order = append(order, key)
		}
		g.actions = append(g.actions, action)
	}
	var out []statement
	for _, key := range order {
		g := groups[key]
		sort.Strings(g.actions)
		var resource any = g.resources
		if len(g.resources) == 1 {
			resource = g.resources[0]
		}
		out = append(out, statement{Effect: "Allow", Action: g.actions, Resource: resource})
	}
	return out
}

func secretStatements(bindings []config.SecretBinding, ctx secretContext) ([]statement, error) {
	var read, byPath actionResources
	list := false
	decrypt := map[string]bool{}
	for _, b := range bindings {
		region := b.Region
		if region == "" {
			region = ctx.Region
		}
		base := func(service string) string { return fmt.Sprintf("arn:aws:%s:%s:%s", service, region, ctx.Account) }
		if b.Service == "ssm" {
			parameter := func(suffix string) string { return base("ssm") + ":parameter" + b.Path + suffix }
			if b.All {
				byPath.add("ssm:GetParametersByPath", parameter(""))
				byPath.add("ssm:GetParametersByPath", parameter("/*"))
				read.add("ssm:GetParameter", parameter("/*"))
				read.add("ssm:GetParameters", parameter("/*"))
			} else {
				read.add("ssm:GetParameter", parameter("/"+b.Name))
				read.add("ssm:GetParameters", parameter("/"+b.Name))
			}
		} else {
			secret := func(suffix string) string { return base("secretsmanager") + ":secret:" + b.Path + suffix }
			if b.All {
				read.add("secretsmanager:GetSecretValue", secret("/*"))
				list = true
			} else {
				read.add("secretsmanager:GetSecretValue", secret("/"+b.Name+"-??????"))
			}
		}
		if b.KMSKey != "" {
			arn, err := keyArn(b.KMSKey, region, ctx.Account)
			if err != nil {
				return nil, err
			}
			decrypt[arn] = true
		}
	}
	statements := append(read.statements(), byPath.statements()...)
	if list {
		statements = append(statements, statement{Effect: "Allow", Action: []string{"secretsmanager:ListSecrets"}, Resource: "*"})
	}
	if len(decrypt) > 0 {
		statements = append(statements, statement{Effect: "Allow", Action: []string{"kms:Decrypt"}, Resource: sortedKeys(decrypt)})
	}
	return statements, nil
}
