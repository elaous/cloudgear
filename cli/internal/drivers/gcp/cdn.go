package gcp

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	publicRole        = "roles/storage.legacyObjectReader"
	allUsers          = "allUsers"
	cdnInUseAttempts  = 12
	cdnInUseWait      = 10 * time.Second
	dnsTTL            = 300
	loadBalancingMode = "EXTERNAL_MANAGED"
)

func publicRefused(bucket string) string {
	return fmt.Sprintf(`GCS refused to make bucket "%s" public. An organization policy can forbid it: check constraints/storage.publicAccessPrevention and iam.allowedPolicyMemberDomains (domain-restricted sharing)`, bucket)
}

// InvalidateCache clears a URL map's cache for the host; the path pattern may end in "*".
func InvalidateCache(ctx context.Context, edge EdgeDeps, project, urlMap, host string, paths []string) error {
	for _, path := range paths {
		url := fmt.Sprintf("%s/projects/%s/global/urlMaps/%s/invalidateCache", compute, project, urlMap)
		if err := edge.computeCall(ctx, project, http.MethodPost, url, map[string]any{"host": host, "path": path}); err != nil {
			return err
		}
	}
	return nil
}

type cdnNames struct {
	address, backendBucket, urlMap, httpsProxy, httpsRule, redirectMap, httpProxy, httpRule, certificateMap, certificateEntry string
}

func namesFor(domain string) cdnNames {
	return cdnNames{
		address:          edgeID(domain, "-ip"),
		backendBucket:    edgeID(domain, "-bucket"),
		urlMap:           edgeID(domain, "-map"),
		httpsProxy:       edgeID(domain, "-https"),
		httpsRule:        edgeID(domain, "-https-rule"),
		redirectMap:      edgeID(domain, "-redirect"),
		httpProxy:        edgeID(domain, "-http"),
		httpRule:         edgeID(domain, "-http-rule"),
		certificateMap:   edgeID(domain, "-certs"),
		certificateEntry: edgeID(domain, "-entry"),
	}
}

func computeURL(project, collection, name string) string {
	url := fmt.Sprintf("%s/projects/%s/global/%s", compute, project, collection)
	if name != "" {
		url += "/" + name
	}
	return url
}

var projectsPrefix = regexp.MustCompile(`^.*?(projects/)`)

func relative(value any) (string, bool) {
	s, ok := value.(string)
	if !ok {
		return "", false
	}
	return projectsPrefix.ReplaceAllString(s, "$1"), true
}

var checkedFields = map[string][]string{
	"backendBuckets":     {"bucketName"},
	"urlMaps":            {"defaultService"},
	"targetHttpsProxies": {"urlMap", "certificateMap"},
	"targetHttpProxies":  {"urlMap"},
	"forwardingRules":    {"target", "portRange"},
}

type cdnDriver struct {
	deps Deps
	edge EdgeDeps
}

// insert creates a global Compute resource. One that already exists under our name is ours only if it matches.
func (d *cdnDriver) insert(ctx context.Context, project, collection string, body map[string]any) error {
	err := d.edge.computeCall(ctx, project, http.MethodPost, computeURL(project, collection, ""), body)
	if err == nil || statusOf(err) != http.StatusConflict {
		return err
	}
	var found map[string]any
	if err := d.edge.HTTP.Do(ctx, http.MethodGet, computeURL(project, collection, body["name"].(string)), nil, &found); err != nil {
		return err
	}
	for _, field := range checkedFields[collection] {
		wanted, set := body[field]
		if !set || wanted == nil {
			continue
		}
		have, haveOK := relative(found[field])
		want, _ := relative(wanted)
		if !haveOK || have != want {
			return fmt.Errorf(`%s "%s" already exists with a different %s; remove it or use another name`, collection, body["name"], field)
		}
	}
	return nil
}

func (d *cdnDriver) remove(ctx context.Context, project, collection, name string) error {
	if name == "" {
		return nil
	}
	for attempt := 0; ; attempt++ {
		err := d.edge.computeCall(ctx, project, http.MethodDelete, computeURL(project, collection, name), nil)
		if err == nil || statusOf(err) == http.StatusNotFound {
			return nil
		}
		if !isInUse(err) || attempt >= cdnInUseAttempts {
			return err
		}
		if err := d.edge.sleep(ctx, cdnInUseWait); err != nil {
			return err
		}
	}
}

func (d *cdnDriver) removeMapEntry(ctx context.Context, project, certificateMap, entry string) error {
	url := fmt.Sprintf("%s/projects/%s/locations/global/certificateMaps/%s/certificateMapEntries/%s", certificateManager, project, certificateMap, entry)
	if err := d.edge.certificateCall(ctx, http.MethodDelete, url, nil); err != nil && statusOf(err) != http.StatusNotFound {
		return err
	}
	return nil
}

func (d *cdnDriver) createCertificateMap(ctx context.Context, project, domain, certificate string, out *outputs) error {
	n := namesFor(domain)
	base := fmt.Sprintf("%s/projects/%s/locations/global", certificateManager, project)
	if out.get("certificate_map") == "" {
		err := d.edge.certificateCall(ctx, http.MethodPost, fmt.Sprintf("%s/certificateMaps?certificateMapId=%s", base, n.certificateMap), map[string]any{})
		if err != nil && statusOf(err) != http.StatusConflict {
			return err
		}
		out.set("certificate_map", n.certificateMap)
	}
	if previous := out.get("map_certificate"); previous != "" && previous != certificate {
		if err := d.removeMapEntry(ctx, project, n.certificateMap, n.certificateEntry); err != nil {
			return err
		}
		out.delete("map_certificate")
	}
	if out.get("map_certificate") == "" {
		url := fmt.Sprintf("%s/certificateMaps/%s/certificateMapEntries?certificateMapEntryId=%s", base, n.certificateMap, n.certificateEntry)
		err := d.edge.certificateCall(ctx, http.MethodPost, url, map[string]any{"hostname": domain, "certificates": []string{certificate}})
		if err != nil && statusOf(err) != http.StatusConflict {
			return err
		}
		out.set("map_certificate", certificate)
	}
	return nil
}

func (d *cdnDriver) makePublic(ctx context.Context, project, bucket string, out *outputs) error {
	if out.get("public_bucket") == bucket {
		return nil
	}
	storage := d.deps.Storage(project)
	metadata, err := storage.Bucket(bucket).Metadata(ctx)
	if err != nil {
		return err
	}
	if iam, _ := metadata["iamConfiguration"].(map[string]any); iam != nil && iam["publicAccessPrevention"] == "enforced" {
		return fmt.Errorf(`Bucket "%s" has public access prevention enforced, and cloudgear never changes an imported bucket; set it to inherited yourself, or let cloudgear create the bucket with public_read`, bucket)
	}
	added, err := changeGrant(ctx, storage, Grant{Bucket: bucket, Role: publicRole}, allUsers, true)
	if err != nil {
		if status := statusOf(err); status == 400 || status == 403 || status == 412 {
			return fmt.Errorf("%s; a missing storage.buckets.setIamPolicy permission gives the same error: %s", publicRefused(bucket), err)
		}
		return err
	}
	// The new bucket is readable before the old one is released, so the site stays up.
	if previous := out.get("public_bucket"); previous != "" && out.get("public_binding") == "added" {
		if _, err := changeGrant(ctx, storage, Grant{Bucket: previous, Role: publicRole}, allUsers, false); err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	if added {
		out.set("public_binding", "added")
	} else {
		out.set("public_binding", "existing")
	}
	out.set("public_bucket", bucket)
	if added {
		d.deps.log(fmt.Sprintf("made bucket %s readable by everyone", bucket))
	} else {
		d.deps.log(fmt.Sprintf("bucket %s was already readable by everyone", bucket))
	}
	return nil
}

func (d *cdnDriver) converge(ctx context.Context, spec jsonx.Object, out *outputs, dc apply.DriverContext) (apply.Outputs, error) {
	domain := text(spec, "domain")
	project := out.get("project")
	if project == "" {
		var err error
		if project, err = resolveProject(ctx, d.deps, text(spec, "project"), fmt.Sprintf(`CDN "%s"`, domain)); err != nil {
			return nil, err
		}
	}
	out.set("project", project)
	certificateDomain := text(spec, "certificate_domain")
	if certificateDomain == "" {
		certificateDomain = domain
	}
	var certificateName string
	if entry, ok := dc.Entry(state.Key("@gcp.Certificate", certificateDomain)); ok {
		certificateName = text(entry.Outputs, "certificate")
	}
	if certificateName == "" {
		return nil, fmt.Errorf(`The certificate for "%s" has no Certificate Manager certificate yet; apply it first`, certificateDomain)
	}
	if err := d.steps(ctx, spec, out, project, certificateName); err != nil {
		if out.len() > 1 {
			return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
		}
		return nil, err
	}
	return out.object(), nil
}

func (d *cdnDriver) steps(ctx context.Context, spec jsonx.Object, out *outputs, project, certificateName string) error {
	domain := text(spec, "domain")
	bucket := text(spec, "bucket")
	n := namesFor(domain)
	log := d.deps.log
	edge := d.edge
	if out.get("address") == "" {
		if err := d.insert(ctx, project, "addresses", map[string]any{"name": n.address, "ipVersion": "IPV4", "addressType": "EXTERNAL"}); err != nil {
			return err
		}
		var address struct {
			Address string `json:"address"`
		}
		if err := edge.HTTP.Do(ctx, http.MethodGet, computeURL(project, "addresses", n.address), nil, &address); err != nil {
			return err
		}
		if address.Address == "" {
			return fmt.Errorf("Compute gave no IP address for %s", n.address)
		}
		out.set("address", address.Address)
		out.set("address_name", n.address)
		log("reserved the address " + address.Address)
	}
	if out.get("backend_bucket") == "" {
		body := map[string]any{"name": n.backendBucket, "bucketName": bucket, "enableCdn": true, "cdnPolicy": map[string]any{"cacheMode": "CACHE_ALL_STATIC"}}
		if err := d.insert(ctx, project, "backendBuckets", body); err != nil {
			return err
		}
		out.set("backend_bucket", n.backendBucket)
		out.set("bucket", bucket)
		log("created the backend bucket for " + bucket)
	} else if out.get("bucket") != bucket {
		if err := edge.computeCall(ctx, project, http.MethodPatch, computeURL(project, "backendBuckets", n.backendBucket), map[string]any{"bucketName": bucket}); err != nil {
			return err
		}
		out.set("bucket", bucket)
		log("pointed the backend bucket at " + bucket)
	}
	if err := d.makePublic(ctx, project, bucket, out); err != nil {
		return err
	}
	if err := d.createCertificateMap(ctx, project, domain, certificateName, out); err != nil {
		return err
	}
	mapURL := computeURL(project, "urlMaps", n.urlMap)
	if out.get("url_map") == "" {
		if err := d.insert(ctx, project, "urlMaps", map[string]any{"name": n.urlMap, "defaultService": computeURL(project, "backendBuckets", n.backendBucket)}); err != nil {
			return err
		}
		out.set("url_map", n.urlMap)
	}
	if out.get("https_proxy") == "" {
		body := map[string]any{"name": n.httpsProxy, "urlMap": mapURL, "certificateMap": fmt.Sprintf("//certificatemanager.googleapis.com/projects/%s/locations/global/certificateMaps/%s", project, n.certificateMap)}
		if err := d.insert(ctx, project, "targetHttpsProxies", body); err != nil {
			return err
		}
		out.set("https_proxy", n.httpsProxy)
	}
	if out.get("https_rule") == "" {
		body := map[string]any{"name": n.httpsRule, "IPAddress": out.get("address"), "IPProtocol": "TCP", "portRange": "443", "target": computeURL(project, "targetHttpsProxies", n.httpsProxy), "loadBalancingScheme": loadBalancingMode}
		if err := d.insert(ctx, project, "forwardingRules", body); err != nil {
			return err
		}
		out.set("https_rule", n.httpsRule)
		log("created the HTTPS forwarding rule")
	}
	if out.get("redirect_map") == "" {
		body := map[string]any{"name": n.redirectMap, "defaultUrlRedirect": map[string]any{"httpsRedirect": true, "redirectResponseCode": "MOVED_PERMANENTLY_DEFAULT", "stripQuery": false}}
		if err := d.insert(ctx, project, "urlMaps", body); err != nil {
			return err
		}
		out.set("redirect_map", n.redirectMap)
	}
	if out.get("http_proxy") == "" {
		if err := d.insert(ctx, project, "targetHttpProxies", map[string]any{"name": n.httpProxy, "urlMap": computeURL(project, "urlMaps", n.redirectMap)}); err != nil {
			return err
		}
		out.set("http_proxy", n.httpProxy)
	}
	if out.get("http_rule") == "" {
		body := map[string]any{"name": n.httpRule, "IPAddress": out.get("address"), "IPProtocol": "TCP", "portRange": "80", "target": computeURL(project, "targetHttpProxies", n.httpProxy), "loadBalancingScheme": loadBalancingMode}
		if err := d.insert(ctx, project, "forwardingRules", body); err != nil {
			return err
		}
		out.set("http_rule", n.httpRule)
		log("created the HTTP to HTTPS redirect")
	}
	driver, err := edge.dnsFor(ctx, spec)
	if err != nil {
		return err
	}
	taken, err := driver.Get(ctx, domain, dns.CNAME)
	if err != nil {
		return err
	}
	if taken != nil {
		return fmt.Errorf("DNS record %s already exists (CNAME %s); remove it so the CDN can use the name", domain, firstValue(taken))
	}
	existing, err := driver.Get(ctx, domain, dns.A)
	if err != nil {
		return err
	}
	if existing != nil && !sameTarget(firstValue(existing), out.get("address")) {
		return fmt.Errorf("DNS record %s already exists (A %s); remove it so the CDN can use the name", domain, firstValue(existing))
	}
	if existing == nil {
		if err := driver.Upsert(ctx, dns.Record{Name: domain, Type: dns.A, Values: []string{out.get("address")}, TTL: dnsTTL}); err != nil {
			return err
		}
		log(fmt.Sprintf("pointed %s at %s", domain, out.get("address")))
	}
	out.set("a_record", domain)
	out.set("url", "https://"+domain)
	return nil
}

func (d *cdnDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	return d.converge(ctx, entry.Spec, newOutputs(nil), dc)
}

func (d *cdnDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	wanted, recorded := text(entry.Spec, "project"), text(current.Outputs, "project")
	if wanted != "" && recorded != "" && wanted != recorded {
		return nil, fmt.Errorf("CDN %s is in project %s and cannot move to %s", entry.PhysicalName, recorded, wanted)
	}
	return d.converge(ctx, entry.Spec, newOutputs(current.Outputs), dc)
}

func (d *cdnDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	o := current.Outputs
	project := text(o, "project")
	if project == "" {
		var err error
		if project, err = resolveProject(ctx, d.deps, text(current.Spec, "project"), fmt.Sprintf(`CDN "%s"`, current.PhysicalName)); err != nil {
			return err
		}
	}
	domain := text(current.Spec, "domain")
	n := namesFor(domain)
	if text(o, "a_record") != "" {
		driver, err := d.edge.dnsFor(ctx, current.Spec)
		if err != nil {
			return err
		}
		record, err := driver.Get(ctx, domain, dns.A)
		if err != nil {
			return err
		}
		switch {
		case record != nil && sameTarget(firstValue(record), text(o, "address")):
			if err := driver.Remove(ctx, domain, dns.A); err != nil {
				return err
			}
		case record != nil:
			d.deps.log(fmt.Sprintf("leaving the A record %s: it no longer points at %s", domain, text(o, "address")))
		}
	}
	named := func(output, name string) string {
		if text(o, output) == "" {
			return ""
		}
		return name
	}
	steps := []struct{ collection, name string }{
		{"forwardingRules", named("http_rule", n.httpRule)},
		{"forwardingRules", named("https_rule", n.httpsRule)},
		{"targetHttpProxies", named("http_proxy", n.httpProxy)},
		{"targetHttpsProxies", named("https_proxy", n.httpsProxy)},
		{"urlMaps", named("redirect_map", n.redirectMap)},
		{"urlMaps", named("url_map", n.urlMap)},
	}
	for _, step := range steps {
		if err := d.remove(ctx, project, step.collection, step.name); err != nil {
			return err
		}
	}
	if text(o, "certificate_map") != "" {
		if err := d.removeMapEntry(ctx, project, n.certificateMap, n.certificateEntry); err != nil {
			return err
		}
		url := fmt.Sprintf("%s/projects/%s/locations/global/certificateMaps/%s", certificateManager, project, n.certificateMap)
		if err := d.edge.certificateCall(ctx, http.MethodDelete, url, nil); err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	if err := d.remove(ctx, project, "backendBuckets", named("backend_bucket", n.backendBucket)); err != nil {
		return err
	}
	if err := d.remove(ctx, project, "addresses", named("address_name", n.address)); err != nil {
		return err
	}
	if text(o, "public_binding") == "added" && text(o, "public_bucket") != "" {
		bucket := text(o, "public_bucket")
		if _, err := changeGrant(ctx, d.deps.Storage(project), Grant{Bucket: bucket, Role: publicRole}, allUsers, false); err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
		d.deps.log(fmt.Sprintf("removed public read from bucket %s", bucket))
	}
	return nil
}
