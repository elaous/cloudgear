package gcp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	issueAttempts       = 180
	issueWait           = 10 * time.Second
	certInUseAttempts   = 30
	certInUseWait       = 20 * time.Second
	authorizationRecTTL = 300
)

// authorizedDomain is the domain a DNS authorization is for: a certificate for a wildcard is authorized on its parent.
func authorizedDomain(domain string) string { return strings.TrimPrefix(domain, "*.") }

type certificateDriver struct {
	deps Deps
	edge EdgeDeps
}

func parentOf(project string) string { return fmt.Sprintf("projects/%s/locations/global", project) }

func firstValue(r *dns.Record) string {
	if len(r.Values) == 0 {
		return ""
	}
	return r.Values[0]
}

// converge runs each step unless its output is already recorded, so a rerun resumes after a failure.
func (d *certificateDriver) converge(ctx context.Context, spec jsonx.Object, out *outputs) (apply.Outputs, error) {
	domain := text(spec, "domain")
	project := out.get("project")
	if project == "" {
		var err error
		if project, err = resolveProject(ctx, d.deps, text(spec, "project"), fmt.Sprintf(`Certificate "%s"`, domain)); err != nil {
			return nil, err
		}
	}
	out.set("project", project)
	if err := d.steps(ctx, spec, out, project); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
	}
	return out.object(), nil
}

func (d *certificateDriver) steps(ctx context.Context, spec jsonx.Object, out *outputs, project string) error {
	domain := text(spec, "domain")
	id := edgeID(domain, "")
	base := parentOf(project)
	log := d.deps.log
	edge := d.edge
	if out.get("dns_authorization") == "" {
		out.set("dns_authorization", fmt.Sprintf("%s/dnsAuthorizations/%s", base, id))
		err := edge.certificateCall(ctx, http.MethodPost, fmt.Sprintf("%s/%s/dnsAuthorizations?dnsAuthorizationId=%s", certificateManager, base, id), map[string]any{"domain": authorizedDomain(domain)})
		if err == nil {
			log("created a DNS authorization for " + domain)
		} else {
			if statusOf(err) != http.StatusConflict {
				return err
			}
			var found struct {
				Domain string `json:"domain"`
			}
			if err := edge.HTTP.Do(ctx, http.MethodGet, certificateManager+"/"+out.get("dns_authorization"), nil, &found); err != nil {
				return err
			}
			if found.Domain != authorizedDomain(domain) {
				return fmt.Errorf("The DNS authorization %s exists for %s, not %s; remove it or use another name", out.get("dns_authorization"), found.Domain, authorizedDomain(domain))
			}
		}
	}
	if out.get("validation_name") == "" {
		var authorization struct {
			DNSResourceRecord *struct{ Name, Data string } `json:"dnsResourceRecord"`
		}
		if err := edge.HTTP.Do(ctx, http.MethodGet, certificateManager+"/"+out.get("dns_authorization"), nil, &authorization); err != nil {
			return err
		}
		record := authorization.DNSResourceRecord
		if record == nil {
			return fmt.Errorf("Certificate Manager gave no DNS record for %s", out.get("dns_authorization"))
		}
		name := strings.TrimSuffix(record.Name, ".")
		driver, err := edge.dnsFor(ctx, spec)
		if err != nil {
			return err
		}
		existing, err := driver.Get(ctx, name, dns.CNAME)
		if err != nil {
			return err
		}
		if existing != nil && !sameTarget(firstValue(existing), record.Data) {
			return fmt.Errorf("DNS record %s already exists with a different value (%s); remove it so the certificate can be authorized", name, firstValue(existing))
		}
		if existing == nil {
			if err := driver.Upsert(ctx, dns.Record{Name: name, Type: dns.CNAME, Values: []string{record.Data}, TTL: authorizationRecTTL}); err != nil {
				return err
			}
		}
		out.set("validation_name", name)
		out.set("validation_value", record.Data)
		if existing != nil {
			log(fmt.Sprintf("authorization record %s is already in place", name))
		} else {
			log(fmt.Sprintf("wrote authorization record %s", name))
		}
	}
	if out.get("certificate") == "" {
		out.set("certificate", fmt.Sprintf("%s/certificates/%s", base, id))
		body := map[string]any{"managed": map[string]any{"domains": []string{domain}, "dnsAuthorizations": []string{out.get("dns_authorization")}}}
		err := edge.certificateCall(ctx, http.MethodPost, fmt.Sprintf("%s/%s/certificates?certificateId=%s", certificateManager, base, id), body)
		if err == nil {
			log("requested a certificate for " + domain)
		} else {
			if statusOf(err) != http.StatusConflict {
				return err
			}
			var found struct {
				Managed struct {
					Domains []string `json:"domains"`
				} `json:"managed"`
			}
			if err := edge.HTTP.Do(ctx, http.MethodGet, certificateManager+"/"+out.get("certificate"), nil, &found); err != nil {
				return err
			}
			if !slices.Contains(found.Managed.Domains, domain) {
				return fmt.Errorf("The certificate %s exists for other domains; remove it or use another name", out.get("certificate"))
			}
		}
	}
	log("waiting for the certificate to be issued")
	for attempt := 0; attempt < issueAttempts; attempt++ {
		var certificate struct {
			Managed struct {
				State             string                             `json:"state"`
				ProvisioningIssue *struct{ Details, Reason *string } `json:"provisioningIssue"`
			} `json:"managed"`
		}
		if err := edge.HTTP.Do(ctx, http.MethodGet, certificateManager+"/"+out.get("certificate"), nil, &certificate); err != nil {
			if statusOf(err) != http.StatusNotFound {
				return err
			}
			out.delete("certificate")
			return fmt.Errorf("Certificate for %s was not created; apply again", domain)
		}
		switch certificate.Managed.State {
		case "ACTIVE":
			log("certificate issued")
			return nil
		case "FAILED":
			reason := "no reason given"
			if issue := certificate.Managed.ProvisioningIssue; issue != nil {
				switch {
				case issue.Details != nil:
					reason = *issue.Details
				case issue.Reason != nil:
					reason = *issue.Reason
				}
			}
			// A failed certificate never recovers; the next apply requests a new one.
			_ = edge.certificateCall(ctx, http.MethodDelete, certificateManager+"/"+out.get("certificate"), nil)
			out.delete("certificate")
			return fmt.Errorf("Certificate for %s failed: %s. It was deleted; fix the authorization record %s and apply again", domain, reason, out.get("validation_name"))
		}
		if err := edge.sleep(ctx, issueWait); err != nil {
			return err
		}
	}
	return fmt.Errorf("Timed out waiting for certificate %s; check the authorization record %s", out.get("certificate"), out.get("validation_name"))
}

func (d *certificateDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := entry.Spec
	domain := text(spec, "domain")
	_, taken := dc.Entry(state.Key("@gcp.CloudCdn", domain))
	if forEndpoint, _ := spec.MustGet("for_endpoint").(jsonx.Bool); bool(forEndpoint) && !taken && !strings.HasPrefix(domain, "*.") {
		driver, err := d.edge.dnsFor(ctx, spec)
		if err != nil {
			return nil, err
		}
		for _, recordType := range []dns.RecordType{dns.A, dns.CNAME} {
			record, err := driver.Get(ctx, domain, recordType)
			if err != nil {
				return nil, err
			}
			if record != nil {
				return nil, fmt.Errorf("DNS record %s already exists (%s %s); remove it or serve the site from another name", domain, recordType, firstValue(record))
			}
		}
	}
	return d.converge(ctx, spec, newOutputs(nil))
}

func (d *certificateDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	wanted, recorded := text(entry.Spec, "project"), text(current.Outputs, "project")
	if wanted != "" && recorded != "" && wanted != recorded {
		return nil, fmt.Errorf("Certificate %s is in project %s and cannot move to %s", entry.PhysicalName, recorded, wanted)
	}
	return d.converge(ctx, entry.Spec, newOutputs(current.Outputs))
}

func (d *certificateDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if name := text(current.Outputs, "validation_name"); name != "" {
		d.deps.log(fmt.Sprintf("leaving the authorization record %s in place", name))
	}
	remove := func(name string) error {
		if name == "" {
			return nil
		}
		for attempt := 0; ; attempt++ {
			err := d.edge.certificateCall(ctx, http.MethodDelete, certificateManager+"/"+name, nil)
			if err == nil || statusOf(err) == http.StatusNotFound {
				return nil
			}
			if !isInUse(err) || attempt >= certInUseAttempts {
				return err
			}
			if err := d.edge.sleep(ctx, certInUseWait); err != nil {
				return err
			}
		}
	}
	// The load balancer lets go of the certificate after the CDN is gone.
	if err := remove(text(current.Outputs, "certificate")); err != nil {
		return err
	}
	return remove(text(current.Outputs, "dns_authorization"))
}
