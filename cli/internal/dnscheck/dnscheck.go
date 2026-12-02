// Package dnscheck looks at the DNS a plan is about to need, as src/dnscheck.ts does.
package dnscheck

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// Lookup answers what DNS answers.
type Lookup interface {
	// Records are the names or addresses a host answers with; none when it has no records.
	Records(ctx context.Context, host string) ([]string, error)
	Nameservers(ctx context.Context, zone string) ([]string, error)
}

// Check is what the lookups found.
type Check struct{ Problems, Unchecked []string }

var endpoints = map[string]bool{"@aws.CloudFront": true, "@aws.ApiGateway": true, "@gcp.CloudCdn": true}
var dnsTypes = map[string]bool{"@aws.CloudFront": true, "@aws.ApiGateway": true, "@gcp.CloudCdn": true, "@aws.Certificate": true, "@gcp.Certificate": true}

func jsLess(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// sortUTF16 is JavaScript's default sort: by UTF-16 code unit.
func sortUTF16(list []string) {
	sort.SliceStable(list, func(i, j int) bool { return jsLess(list[i], list[j]) })
}

type result struct{ problem, unchecked string }

func randomLabel() string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, 8)
	for i := range out {
		out[i] = alphabet[rand.Intn(len(alphabet))]
	}
	return string(out)
}

func specString(entry *plan.DesiredEntry, key string) string {
	v, _ := entry.Spec.Get(key)
	s, _ := v.(jsonx.String)
	return string(s)
}

// Run is checkDns: it looks only at what the plan is about to create or change; destroys are not checked.
func Run(ctx context.Context, actions []plan.Action, lookup Lookup) Check {
	var out Check
	zones := map[string]bool{}
	var hostOrder []string
	hosts := map[string]string{}
	for _, a := range actions {
		if a.Desired == nil || !dnsTypes[a.Type] || (a.Op != plan.Create && a.Op != plan.Update) {
			continue
		}
		if zone := specString(a.Desired, "dns_zone"); zone != "" {
			zones[zone] = true
		}
		if domain := specString(a.Desired, "domain"); a.Op == plan.Create && endpoints[a.Type] && domain != "" {
			if _, seen := hosts[domain]; !seen {
				hostOrder = append(hostOrder, domain)
			}
			hosts[domain] = a.Type
		}
	}
	if len(zones) == 0 && len(hosts) == 0 {
		return out
	}
	root, err := lookup.Nameservers(ctx, ".")
	if err == nil && len(root) == 0 {
		err = fmt.Errorf("the root zone has no answer")
	}
	if err != nil {
		out.Unchecked = append(out.Unchecked, fmt.Sprintf("no DNS resolver answered (%s); nothing was checked", err))
		return out
	}
	delegated := func(zone string) (bool, error) {
		labels := strings.Split(zone, ".")
		for from := 0; len(labels)-from >= 2; from++ {
			ns, err := lookup.Nameservers(ctx, strings.Join(labels[from:], "."))
			if err != nil {
				return false, err
			}
			if len(ns) > 0 {
				return true, nil
			}
		}
		return false, nil
	}
	zoneNames := make([]string, 0, len(zones))
	for z := range zones {
		zoneNames = append(zoneNames, z)
	}
	sortUTF16(zoneNames)
	zoneResults := make([]result, len(zoneNames))
	var wg sync.WaitGroup
	for i, zone := range zoneNames {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := delegated(zone)
			switch {
			case err != nil:
				zoneResults[i] = result{unchecked: fmt.Sprintf("could not look up the name servers of %s (%s)", zone, err)}
			case !ok:
				zoneResults[i] = result{problem: fmt.Sprintf("the zone %s has no name servers in public DNS, nor does any parent of it; it is not delegated, so records written to it will not resolve", zone)}
			}
		}()
	}
	// The TypeScript sorts the [host, type] entries as the text "host,type".
	entries := make([]string, len(hostOrder))
	for i, h := range hostOrder {
		entries[i] = h + "," + hosts[h]
	}
	sortUTF16(entries)
	hostResults := make([]result, len(entries))
	for i, entry := range entries {
		// The type is what follows the last comma.
		cut := strings.LastIndex(entry, ",")
		host, typ := entry[:cut], entry[cut+1:]
		wg.Add(1)
		go func() {
			defer wg.Done()
			found, err := lookup.Records(ctx, host)
			if err != nil {
				hostResults[i] = result{unchecked: fmt.Sprintf("could not look up %s (%s)", host, err)}
				return
			}
			if len(found) == 0 {
				return
			}
			parent := strings.Join(strings.Split(host, ".")[1:], ".")
			if parent != "" {
				probe, err := lookup.Records(ctx, "cloudgear-probe-"+randomLabel()+"."+parent)
				if err != nil {
					hostResults[i] = result{unchecked: fmt.Sprintf("could not look up %s (%s)", host, err)}
					return
				}
				if len(probe) > 0 {
					hostResults[i] = result{unchecked: fmt.Sprintf("a wildcard record under %s answers for any name, so %s was not checked", parent, host)}
					return
				}
			}
			kind := "CDN"
			if typ == "@aws.ApiGateway" {
				kind = "API"
			}
			hostResults[i] = result{problem: fmt.Sprintf("%s already resolves to %s; creating its %s would fail or take over the name. Import the existing resource, or remove the record", host, strings.Join(found, ", "), kind)}
		}()
	}
	wg.Wait()
	for _, r := range append(zoneResults, hostResults...) {
		if r.problem != "" {
			out.Problems = append(out.Problems, r.problem)
		}
		if r.unchecked != "" {
			out.Unchecked = append(out.Unchecked, r.unchecked)
		}
	}
	return out
}

// Format is formatDnsCheck.
func Format(c Check) string {
	var lines []string
	for _, p := range c.Problems {
		lines = append(lines, "  - "+p)
	}
	for _, u := range c.Unchecked {
		lines = append(lines, "  (unchecked) "+u)
	}
	return strings.Join(lines, "\n")
}

// SystemLookup asks the system's resolver, or the server given; one try with a 2 second timeout, as the TypeScript does.
func SystemLookup(server string) Lookup {
	resolver := &net.Resolver{PreferGo: true}
	if server != "" {
		address := server
		if _, _, err := net.SplitHostPort(server); err != nil {
			address = net.JoinHostPort(strings.Trim(server, "[]"), "53")
		}
		resolver.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, address)
		}
	}
	return systemLookup{resolver}
}

type systemLookup struct{ r *net.Resolver }

func notFound(err error) bool {
	var dns *net.DNSError
	return err != nil && errors.As(err, &dns) && dns.IsNotFound
}

func (s systemLookup) Records(ctx context.Context, host string) ([]string, error) {
	var found []string
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cname, err := s.r.LookupCNAME(ctx, host)
	if err != nil && !notFound(err) {
		return nil, err
	}
	// Go answers the host itself when it has no CNAME record.
	if err == nil && strings.TrimSuffix(cname, ".") != strings.TrimSuffix(host, ".") {
		found = append(found, strings.TrimSuffix(cname, "."))
	}
	for _, network := range []string{"ip4", "ip6"} {
		ips, err := s.r.LookupIP(ctx, network, host)
		if err != nil && !notFound(err) {
			return nil, err
		}
		for _, ip := range ips {
			found = append(found, ip.String())
		}
	}
	return found, nil
}

func (s systemLookup) Nameservers(ctx context.Context, zone string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	records, err := s.r.LookupNS(ctx, zone)
	if err != nil {
		if notFound(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = strings.TrimSuffix(r.Host, ".")
	}
	return out, nil
}
