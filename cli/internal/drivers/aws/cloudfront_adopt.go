package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

var distributionArnResource = regexp.MustCompile(`^distribution/([A-Z0-9]+)$`)

// cloudgear builds these origins itself.
var ownOrigin = regexp.MustCompile(`^(cloudgear-site|cloudgear-fn-)`)

type foundDistribution struct{ id, arn, domainName, status string }

func (f foundDistribution) outputs() apply.Outputs {
	status := "InProgress"
	if f.status == "Deployed" {
		status = "Deployed"
	}
	return apply.Out("id", f.id, "arn", f.arn, "domain_name", f.domainName, "url", "https://"+f.domainName, "status", status)
}

type overwrite struct {
	notes   []string
	spec    jsonx.Object
	outputs apply.Outputs
}

func (d cloudFrontDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	spec := parseCDNSpec(entry.Spec)
	api := d.c.cloudfront()
	adoption := func(found foundDistribution, result overwrite) *apply.Adopted {
		outputs := found.outputs()
		for _, m := range result.outputs {
			outputs = outputs.Set(m.Key, m.Value)
		}
		return &apply.Adopted{Outputs: outputs, Notes: result.notes, Spec: result.spec}
	}
	if hint.ARN != "" {
		parsed, err := expectArn(hint.ARN, "cloudfront", "a CloudFront distribution")
		if err != nil {
			return nil, err
		}
		match := distributionArnResource.FindStringSubmatch(parsed.Resource)
		if match == nil {
			return nil, fmt.Errorf(`"%s" is not a CloudFront distribution ARN`, hint.ARN)
		}
		id := match[1]
		got, err := api.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: &id})
		if err != nil {
			if isCode(err, "NoSuchDistribution") {
				return nil, nil
			}
			return nil, err
		}
		distribution := got.Distribution
		if distribution == nil {
			return nil, nil
		}
		var aliases []string
		if distribution.DistributionConfig != nil && distribution.DistributionConfig.Aliases != nil {
			aliases = distribution.DistributionConfig.Aliases.Items
		}
		if !contains(aliases, spec.Domain) {
			listed := strings.Join(aliases, ", ")
			if listed == "" {
				listed = "none"
			}
			return nil, fmt.Errorf("%s does not answer to %s (its aliases: %s)", hint.ARN, spec.Domain, listed)
		}
		found := foundDistribution{id: awssdk.ToString(distribution.Id), arn: hint.ARN, domainName: awssdk.ToString(distribution.DomainName), status: awssdk.ToString(distribution.Status)}
		result, err := d.overwritten(ctx, id, spec, entry, dc)
		if err != nil {
			return nil, err
		}
		return adoption(found, result), nil
	}
	var marker *string
	for {
		list, err := api.ListDistributions(ctx, &cloudfront.ListDistributionsInput{Marker: marker})
		if err != nil {
			return nil, err
		}
		if list.DistributionList == nil {
			return nil, nil
		}
		for _, item := range list.DistributionList.Items {
			if item.Aliases != nil && contains(item.Aliases.Items, spec.Domain) {
				found := foundDistribution{id: awssdk.ToString(item.Id), arn: awssdk.ToString(item.ARN), domainName: awssdk.ToString(item.DomainName), status: awssdk.ToString(item.Status)}
				result, err := d.overwritten(ctx, found.id, spec, entry, dc)
				if err != nil {
					return nil, err
				}
				return adoption(found, result), nil
			}
		}
		if !awssdk.ToBool(list.DistributionList.IsTruncated) {
			return nil, nil
		}
		marker = list.DistributionList.NextMarker
	}
}

func (d cloudFrontDriver) overwritten(ctx context.Context, id string, spec cdnSpec, entry plan.DesiredEntry, dc apply.DriverContext) (overwrite, error) {
	got, err := d.c.cloudfront().GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &id})
	if err != nil {
		return overwrite{}, err
	}
	config := jsonMap{}
	if got.DistributionConfig != nil {
		if config, err = distributionMap(got.DistributionConfig); err != nil {
			return overwrite{}, err
		}
	}
	var notes []string
	var site jsonMap
	if spec.Bucket != "" {
		for _, origin := range mapList(mapAt(config, "Origins"), "Items") {
			if isSiteOrigin(origin, spec) {
				site = origin
				break
			}
		}
	}
	siteOAC := ""
	if site != nil {
		siteOAC = mapString(site, "OriginAccessControlId")
	}
	var reuse apply.Outputs
	if siteOAC != "" {
		reuse = apply.Out("oac_s3", siteOAC, "oac_s3_adopted", "true")
	}
	certificate := ""
	if existing, ok := dc.Entry(state.Key("@aws.Certificate", spec.certificateDomain())); ok {
		certificate = specString(existing.Outputs, "arn")
	}
	attached := attachedOf(config, spec)
	if site != nil && reuse != nil && certificate != "" && len(attached) == 0 {
		region := spec.BucketRegion
		if region == "" {
			region = d.c.region
		}
		builtConfig, err := buildDistributionConfig(spec, distributionInputs{certificateARN: certificate, region: region, oacS3: siteOAC, reference: "r", enabled: true, currentWebACL: mapString(config, "WebACLId")})
		if err != nil {
			return overwrite{}, err
		}
		built, err := distributionMap(&builtConfig)
		if err != nil {
			return overwrite{}, err
		}
		if viewText(managedView(config, mapString(site, "Id"))) == viewText(managedView(built, siteOriginID)) {
			return overwrite{notes: []string{"it already matches the config; apply has nothing to change (its DNS record and bucket policy are not touched until something changes)"}, spec: entry.Spec, outputs: reuse}, nil
		}
	}
	webACL := mapString(config, "WebACLId")
	wantedACL := spec.Options["web_acl"]
	if webACL != "" && wantedACL != "true" && wantedACL != webACL {
		notes = append(notes, fmt.Sprintf("its web ACL (%s) will be detached unless the config sets webAcl: true on this CDN to keep it", webACL))
	}
	if webACL != "" && wantedACL == "true" {
		notes = append(notes, fmt.Sprintf("its web ACL (%s) is kept", webACL))
	}
	notes = append(notes, headersPolicyNotes(config, spec.Options["response_headers_policy"], attached)...)
	liveRoot := mapString(config, "DefaultRootObject")
	if spec.Bucket != "" {
		wanted, set := spec.Options["default_root_object"]
		if !set {
			wanted = "index.html"
		}
		if liveRoot != wanted {
			shownLive, shownWanted := "empty", "it empty"
			if liveRoot != "" {
				shownLive = `"` + liveRoot + `"`
			}
			if wanted != "" {
				shownWanted = `"` + wanted + `"`
			}
			notes = append(notes, fmt.Sprintf(`its default root object is %s; apply will set %s unless the config sets options: { default_root_object: "%s" } on this CDN`, shownLive, shownWanted, liveRoot))
		}
	}
	if spec.Bucket == "" && liveRoot != "" && liveRoot != spec.Options["default_root_object"] {
		notes = append(notes, fmt.Sprintf(`its default root object ("%s") will be removed unless the config sets options: { default_root_object: "%s" }`, liveRoot, liveRoot))
	}
	if mapBool(mapAt(config, "Logging"), "Enabled") {
		notes = append(notes, "its access logging will be turned off")
	}
	if errorResponses := mapNumber(mapAt(config, "CustomErrorResponses"), "Quantity", 0); errorResponses != 0 {
		notes = append(notes, fmt.Sprintf("its %s custom error response(s) will be removed", numberText(errorResponses)))
	}
	if geo := mapString(mapAt(mapAt(config, "Restrictions"), "GeoRestriction"), "RestrictionType"); geo != "" && geo != "none" {
		notes = append(notes, "its geo restriction will be removed")
	}
	keptBehaviors := 0
	ids := make([]string, len(attached))
	for i, item := range attached {
		keptBehaviors += len(item.Behavior)
		ids[i] = item.ID
	}
	droppedBehaviors := int(mapNumber(mapAt(config, "CacheBehaviors"), "Quantity", 0)) - keptBehaviors
	droppedOrigins := 0
	for _, origin := range mapList(mapAt(config, "Origins"), "Items") {
		own := false
		for _, a := range attached {
			own = own || a.ID == mapString(origin, "Id")
		}
		if !own && !isSiteOrigin(origin, spec) {
			droppedOrigins++
		}
	}
	if len(attached) > 0 {
		notes = append(notes, fmt.Sprintf("its %d other origin(s) (%s) and %d path behavior(s) are kept and written to the config as attached origins", len(attached), strings.Join(ids, ", "), keptBehaviors))
	}
	if droppedBehaviors > 0 {
		notes = append(notes, fmt.Sprintf("its %d path behavior(s) will be replaced by the ones from the config", droppedBehaviors))
	}
	if droppedOrigins > 0 {
		notes = append(notes, fmt.Sprintf("its %d origin(s) will be replaced by the ones from the config", droppedOrigins))
	}
	if price := mapString(config, "PriceClass"); price != "" && price != "PriceClass_All" {
		notes = append(notes, fmt.Sprintf("its price class (%s) will be reset unless the config sets price_class", price))
	}
	result := overwrite{notes: notes, outputs: reuse}
	if len(attached) > 0 {
		result.spec = jsonx.Object{}.Set("attached", attachedSpec(attached))
	}
	return result, nil
}

// attachedSpec is the attached origins as a spec records them.
func attachedSpec(items []attachedOrigin) jsonx.Array {
	out := jsonx.Array{}
	for _, item := range items {
		behaviors := jsonx.Array{}
		for _, b := range item.Behavior {
			behaviors = append(behaviors, jsonx.Object{}.Set("path_pattern", jsonx.String(b.PathPattern)).Set("behavior", jsonx.String(b.Behavior)).Set("position", jsonx.Number(strconv.Itoa(b.Position))))
		}
		out = append(out, jsonx.Object{}.Set("id", jsonx.String(item.ID)).Set("origin", jsonx.String(item.Origin)).Set("behavior", behaviors))
	}
	return out
}

func distributionMap(config *types.DistributionConfig) (jsonMap, error) {
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	stripped, _ := withoutNulls(out).(jsonMap)
	if stripped == nil {
		stripped = jsonMap{}
	}
	return stripped, nil
}

func withoutNulls(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := jsonMap{}
		for key, item := range v {
			if item != nil {
				out[key] = withoutNulls(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = withoutNulls(item)
		}
		return out
	}
	return value
}

func headersPolicyNotes(config jsonMap, wanted string, attached []attachedOrigin) []string {
	kept := map[string]bool{}
	for _, a := range attached {
		for _, b := range a.Behavior {
			kept[b.PathPattern] = true
		}
	}
	behaviors := append([]jsonMap{mapAt(config, "DefaultCacheBehavior")}, mapList(mapAt(config, "CacheBehaviors"), "Items")...)
	var notes []string
	for i, b := range behaviors {
		live, pattern := mapString(b, "ResponseHeadersPolicyId"), mapString(b, "PathPattern")
		if live == "" || live == wanted || i > 0 && kept[pattern] {
			continue
		}
		where, change := "", "removed"
		if i > 0 {
			where = " on " + pattern
		}
		if wanted != "" {
			change = "replaced by " + wanted
		}
		notes = append(notes, fmt.Sprintf(`its response headers policy (%s)%s will be %s unless the config sets options: { response_headers_policy: "%s" } on this CDN`, live, where, change, live))
	}
	return notes
}

func mapAt(m jsonMap, key string) jsonMap {
	out, _ := m[key].(map[string]any)
	return out
}

func mapList(m jsonMap, key string) []jsonMap {
	var out []jsonMap
	items, _ := m[key].([]any)
	for _, item := range items {
		if o, ok := item.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func mapString(m jsonMap, key string) string {
	s, _ := m[key].(string)
	return s
}

func mapBool(m jsonMap, key string) bool {
	b, _ := m[key].(bool)
	return b
}

func mapNumber(m jsonMap, key string, fallback float64) float64 {
	if n, ok := m[key].(float64); ok {
		return n
	}
	return fallback
}

func numberText(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func mapStrings(m jsonMap, key string) []string {
	var out []string
	items, _ := m[key].([]any)
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func isSiteOrigin(origin jsonMap, spec cdnSpec) bool {
	if spec.Bucket == "" {
		return false
	}
	rest, ok := strings.CutPrefix(mapString(origin, "DomainName"), spec.Bucket+".s3")
	if !ok || rest == "" || (rest[0] != '.' && rest[0] != '-') {
		return false
	}
	return !strings.HasPrefix(rest[1:], "website")
}

func attachedOf(config jsonMap, spec cdnSpec) []attachedOrigin {
	ownPatterns := map[string]bool{}
	for _, b := range spec.Behaviors {
		ownPatterns[b.Pattern] = true
	}
	reached := mapList(mapAt(config, "CacheBehaviors"), "Items")
	kept := map[string]*attachedOrigin{}
	var order []string
	for _, origin := range mapList(mapAt(config, "Origins"), "Items") {
		id := mapString(origin, "Id")
		if ownOrigin.MatchString(id) {
			continue
		}
		if isSiteOrigin(origin, spec) {
			used := false
			for _, b := range reached {
				used = used || (mapString(b, "TargetOriginId") == id && !ownPatterns[mapString(b, "PathPattern")])
			}
			if !used {
				continue
			}
		}
		text, _ := json.Marshal(origin)
		if _, seen := kept[id]; !seen {
			order = append(order, id)
		}
		kept[id] = &attachedOrigin{ID: id, Origin: string(text)}
	}
	for index, behavior := range reached {
		item := kept[mapString(behavior, "TargetOriginId")]
		if item == nil || ownPatterns[mapString(behavior, "PathPattern")] {
			continue
		}
		text, _ := json.Marshal(behavior)
		item.Behavior = append(item.Behavior, attachedBehavior{PathPattern: mapString(behavior, "PathPattern"), Behavior: string(text), Position: index})
	}
	out := make([]attachedOrigin, 0, len(order))
	for _, id := range order {
		out = append(out, *kept[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return collate.Compare(out[i].ID, out[j].ID) < 0 })
	return out
}

func sortedStrings(items []string) []string {
	out := append([]string{}, items...)
	sort.Strings(out)
	return out
}

func viewText(view any) string {
	data, _ := json.Marshal(view)
	return string(data)
}

func managedView(config jsonMap, siteID string) jsonMap {
	behavior := func(b jsonMap) jsonMap {
		target := mapString(b, "TargetOriginId")
		if target == siteID {
			target = "site"
		}
		return jsonMap{
			"path": mapString(b, "PathPattern"), "target": target, "viewer": mapString(b, "ViewerProtocolPolicy"),
			"methods": sortedStrings(mapStrings(mapAt(b, "AllowedMethods"), "Items")), "cached": sortedStrings(mapStrings(mapAt(mapAt(b, "AllowedMethods"), "CachedMethods"), "Items")),
			"cachePolicy": mapString(b, "CachePolicyId"), "requestPolicy": mapString(b, "OriginRequestPolicyId"), "compress": mapBool(b, "Compress"),
			"functions": mapNumber(mapAt(b, "FunctionAssociations"), "Quantity", 0), "lambdas": mapNumber(mapAt(b, "LambdaFunctionAssociations"), "Quantity", 0),
			"responseHeaders": mapString(b, "ResponseHeadersPolicyId"), "signers": mapBool(mapAt(b, "TrustedSigners"), "Enabled"), "keyGroups": mapBool(mapAt(b, "TrustedKeyGroups"), "Enabled"),
			"smooth": mapBool(b, "SmoothStreaming"), "encryption": mapString(b, "FieldLevelEncryptionId"), "realtimeLog": mapString(b, "RealtimeLogConfigArn"),
		}
	}
	type origin struct {
		id string
		m  jsonMap
	}
	var origins []origin
	for _, o := range mapList(mapAt(config, "Origins"), "Items") {
		id := mapString(o, "Id")
		if id == siteID {
			id = "site"
		}
		_, s3 := o["S3OriginConfig"]
		origins = append(origins, origin{id, jsonMap{
			"id": id, "domain": mapString(o, "DomainName"), "path": mapString(o, "OriginPath"), "oac": mapString(o, "OriginAccessControlId"), "s3": s3,
			"headers": mapNumber(mapAt(o, "CustomHeaders"), "Quantity", 0), "shield": mapBool(mapAt(o, "OriginShield"), "Enabled"),
			"attempts": mapNumber(o, "ConnectionAttempts", 3), "timeout": mapNumber(o, "ConnectionTimeout", 10),
		}})
	}
	sort.SliceStable(origins, func(i, j int) bool { return collate.Compare(origins[i].id, origins[j].id) < 0 })
	originViews := []any{}
	for _, o := range origins {
		originViews = append(originViews, o.m)
	}
	behaviors := []any{}
	for _, b := range mapList(mapAt(config, "CacheBehaviors"), "Items") {
		behaviors = append(behaviors, behavior(b))
	}
	price := mapString(config, "PriceClass")
	if price == "" {
		price = "PriceClass_All"
	}
	enabled := true
	if v, ok := config["Enabled"].(bool); ok {
		enabled = v
	}
	geo := mapString(mapAt(mapAt(config, "Restrictions"), "GeoRestriction"), "RestrictionType")
	if geo == "" {
		geo = "none"
	}
	viewer := mapAt(config, "ViewerCertificate")
	return jsonMap{
		"aliases": sortedStrings(mapStrings(mapAt(config, "Aliases"), "Items")), "root": mapString(config, "DefaultRootObject"), "price": price,
		"acl": mapString(config, "WebACLId"), "ipv6": mapBool(config, "IsIPV6Enabled"), "enabled": enabled, "staging": mapBool(config, "Staging"),
		"continuousDeployment": mapString(config, "ContinuousDeploymentPolicyId"), "originGroups": mapNumber(mapAt(config, "OriginGroups"), "Quantity", 0),
		"origins": originViews, "default": behavior(mapAt(config, "DefaultCacheBehavior")), "behaviors": behaviors,
		"certificate": jsonMap{"arn": mapString(viewer, "ACMCertificateArn"), "method": mapString(viewer, "SSLSupportMethod"), "minimum": mapString(viewer, "MinimumProtocolVersion")},
		"logging":     mapBool(mapAt(config, "Logging"), "Enabled"), "errors": mapNumber(mapAt(config, "CustomErrorResponses"), "Quantity", 0), "geo": geo,
	}
}
