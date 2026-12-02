package dnscheck

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

type oracleCase struct {
	Name    string `json:"name"`
	Actions []struct {
		Op, Type, Domain string
		DNSZone          string `json:"dns_zone"`
	} `json:"actions"`
	Tables struct {
		Nameservers map[string]json.RawMessage `json:"nameservers"`
		Records     map[string]json.RawMessage `json:"records"`
		Wildcards   []string                   `json:"wildcards"`
	} `json:"tables"`
	Expected struct {
		Problems, Unchecked []string
		Text                string
	} `json:"expected"`
}

type scripted struct{ c *oracleCase }

func answer(table map[string]json.RawMessage, key string) ([]string, error) {
	raw, ok := table[key]
	if !ok {
		return nil, nil
	}
	var message string
	if json.Unmarshal(raw, &message) == nil {
		return nil, errors.New(message)
	}
	var list []string
	err := json.Unmarshal(raw, &list)
	return list, err
}

var probe = regexp.MustCompile(`^cloudgear-probe-[a-z0-9]+\.(.+)$`)

func (s scripted) Records(_ context.Context, host string) ([]string, error) {
	if m := probe.FindStringSubmatch(host); m != nil {
		for _, w := range s.c.Tables.Wildcards {
			if w == m[1] {
				return []string{"198.51.100.1"}, nil
			}
		}
	}
	return answer(s.c.Tables.Records, host)
}

func (s scripted) Nameservers(_ context.Context, zone string) ([]string, error) {
	return answer(s.c.Tables.Nameservers, zone)
}

func TestCheckMatchesTheTypeScript(t *testing.T) {
	raw, err := os.ReadFile("../../../tests/oracle-dnscheck/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []oracleCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatalf("only %d cases", len(cases))
	}
	for i := range cases {
		c := &cases[i]
		t.Run(c.Name, func(t *testing.T) {
			var actions []plan.Action
			for _, a := range c.Actions {
				spec := jsonx.Object{}
				if a.Domain != "" {
					spec = append(spec, jsonx.Member{Key: "domain", Value: jsonx.String(a.Domain)})
				}
				if a.DNSZone != "" {
					spec = append(spec, jsonx.Member{Key: "dns_zone", Value: jsonx.String(a.DNSZone)})
				}
				actions = append(actions, plan.Action{Op: plan.Op(a.Op), Type: a.Type, Desired: &plan.DesiredEntry{Spec: spec}})
			}
			got := Run(context.Background(), actions, scripted{c})
			norm := func(s []string) []string {
				if s == nil {
					return []string{}
				}
				return s
			}
			if !reflect.DeepEqual(norm(got.Problems), norm(c.Expected.Problems)) || !reflect.DeepEqual(norm(got.Unchecked), norm(c.Expected.Unchecked)) {
				t.Errorf("got %+v, TypeScript %+v", got, c.Expected)
			}
			if Format(got) != c.Expected.Text {
				t.Errorf("text %q, TypeScript %q", Format(got), c.Expected.Text)
			}
		})
	}
}
