package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	cachingOptimized     = "658327ea-f89d-4fab-a63d-7e88639e58f6"
	cachingDisabled      = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"
	allViewerExceptHost  = "b689b0a8-53d0-40ab-baf2-68738e2966ac"
	deployAttempts       = 180
	cloudFrontPrincipal  = "cloudfront.amazonaws.com"
	maxRouteFunctionSize = 10 * 1024
	cloudFrontRegion     = "us-east-1"
	siteOriginID         = "cloudgear-site"
)

var allMethods = []string{"GET", "HEAD", "OPTIONS", "PUT", "POST", "PATCH", "DELETE"}

type CloudFrontAPI interface {
	CreateDistribution(ctx context.Context, in *cloudfront.CreateDistributionInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateDistributionOutput, error)
	CreateDistributionWithTags(ctx context.Context, in *cloudfront.CreateDistributionWithTagsInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateDistributionWithTagsOutput, error)
	UpdateDistribution(ctx context.Context, in *cloudfront.UpdateDistributionInput, opts ...func(*cloudfront.Options)) (*cloudfront.UpdateDistributionOutput, error)
	GetDistribution(ctx context.Context, in *cloudfront.GetDistributionInput, opts ...func(*cloudfront.Options)) (*cloudfront.GetDistributionOutput, error)
	GetDistributionConfig(ctx context.Context, in *cloudfront.GetDistributionConfigInput, opts ...func(*cloudfront.Options)) (*cloudfront.GetDistributionConfigOutput, error)
	ListDistributions(ctx context.Context, in *cloudfront.ListDistributionsInput, opts ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error)
	DeleteDistribution(ctx context.Context, in *cloudfront.DeleteDistributionInput, opts ...func(*cloudfront.Options)) (*cloudfront.DeleteDistributionOutput, error)
	CreateInvalidation(ctx context.Context, in *cloudfront.CreateInvalidationInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error)
	CreateOriginAccessControl(ctx context.Context, in *cloudfront.CreateOriginAccessControlInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateOriginAccessControlOutput, error)
	GetOriginAccessControl(ctx context.Context, in *cloudfront.GetOriginAccessControlInput, opts ...func(*cloudfront.Options)) (*cloudfront.GetOriginAccessControlOutput, error)
	ListOriginAccessControls(ctx context.Context, in *cloudfront.ListOriginAccessControlsInput, opts ...func(*cloudfront.Options)) (*cloudfront.ListOriginAccessControlsOutput, error)
	DeleteOriginAccessControl(ctx context.Context, in *cloudfront.DeleteOriginAccessControlInput, opts ...func(*cloudfront.Options)) (*cloudfront.DeleteOriginAccessControlOutput, error)
	CreateFunction(ctx context.Context, in *cloudfront.CreateFunctionInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateFunctionOutput, error)
	UpdateFunction(ctx context.Context, in *cloudfront.UpdateFunctionInput, opts ...func(*cloudfront.Options)) (*cloudfront.UpdateFunctionOutput, error)
	DescribeFunction(ctx context.Context, in *cloudfront.DescribeFunctionInput, opts ...func(*cloudfront.Options)) (*cloudfront.DescribeFunctionOutput, error)
	PublishFunction(ctx context.Context, in *cloudfront.PublishFunctionInput, opts ...func(*cloudfront.Options)) (*cloudfront.PublishFunctionOutput, error)
	DeleteFunction(ctx context.Context, in *cloudfront.DeleteFunctionInput, opts ...func(*cloudfront.Options)) (*cloudfront.DeleteFunctionOutput, error)
}

// cloudfront is the CloudFront client; the service lives in us-east-1.
func (c *clients) cloudfront() CloudFrontAPI {
	return clientOf(c, "cloudfront", cloudFrontRegion, func(cfg awssdk.Config) CloudFrontAPI { return cloudfront.NewFromConfig(cfg) })
}

type BucketPolicyAPI interface {
	GetBucketPolicy(ctx context.Context, in *s3.GetBucketPolicyInput, opts ...func(*s3.Options)) (*s3.GetBucketPolicyOutput, error)
	PutBucketPolicy(ctx context.Context, in *s3.PutBucketPolicyInput, opts ...func(*s3.Options)) (*s3.PutBucketPolicyOutput, error)
	DeleteBucketPolicy(ctx context.Context, in *s3.DeleteBucketPolicyInput, opts ...func(*s3.Options)) (*s3.DeleteBucketPolicyOutput, error)
}

func (c *clients) bucketPolicies(region string) BucketPolicyAPI {
	return clientOf(c, "s3policy", region, func(cfg awssdk.Config) BucketPolicyAPI { return s3.NewFromConfig(cfg) })
}

type attachedBehavior struct {
	PathPattern, Behavior string
	Position              int
}

type attachedOrigin struct {
	ID, Origin string
	Behavior   []attachedBehavior
}

// cdnSpec is CdnComparable.
type cdnSpec struct {
	Domain, CertificateDomain, DNSProvider, DNSZone, Bucket, BucketRegion, Path string
	DNSToken                                                                    *config.SecretRef
	Options                                                                     map[string]string
	Behaviors                                                                   []cdnBehavior
	MethodRoutes                                                                []methodRoute
	OpenFunctions                                                               []string
	Attached                                                                    []attachedOrigin
}

type cdnBehavior struct {
	Pattern  string
	Methods  []string
	Function string
}

func parseCDNSpec(o jsonx.Object) cdnSpec {
	s := cdnSpec{
		Domain: specString(o, "domain"), CertificateDomain: specString(o, "certificate_domain"), DNSProvider: specString(o, "dns_provider"),
		DNSZone: specString(o, "dns_zone"), Bucket: specString(o, "bucket"), BucketRegion: specString(o, "bucket_region"), Path: specString(o, "path"),
		DNSToken: parseSecretRef(specObject(o, "dns_token")), Options: optionMap(o),
	}
	for _, item := range specArray(o, "behaviors") {
		if b, ok := item.(jsonx.Object); ok {
			s.Behaviors = append(s.Behaviors, cdnBehavior{Pattern: specString(b, "pattern"), Methods: specStrings(b, "methods"), Function: specString(b, "function")})
		}
	}
	for _, item := range specArray(o, "method_routes") {
		if r, ok := item.(jsonx.Object); ok {
			s.MethodRoutes = append(s.MethodRoutes, methodRoute{Method: specString(r, "method"), Path: specString(r, "path"), Function: specString(r, "function")})
		}
	}
	s.OpenFunctions = specStrings(o, "open_functions")
	for _, item := range specArray(o, "attached") {
		a, ok := item.(jsonx.Object)
		if !ok {
			continue
		}
		origin := attachedOrigin{ID: specString(a, "id"), Origin: specString(a, "origin")}
		for _, b := range specArray(a, "behavior") {
			if bo, ok := b.(jsonx.Object); ok {
				origin.Behavior = append(origin.Behavior, attachedBehavior{PathPattern: specString(bo, "path_pattern"), Behavior: specString(bo, "behavior"), Position: specInt(bo, "position")})
			}
		}
		s.Attached = append(s.Attached, origin)
	}
	return s
}

func (s cdnSpec) certificateDomain() string {
	if s.CertificateDomain != "" {
		return s.CertificateDomain
	}
	return s.Domain
}

// With previous, includes functions of the replaced spec.
func cdnServedFunctions(spec jsonx.Object, withPrevious bool) []string {
	set := map[string]bool{}
	add := func(o jsonx.Object) {
		parsed := parseCDNSpec(o)
		for _, b := range parsed.Behaviors {
			set[b.Function] = true
		}
		for _, r := range parsed.MethodRoutes {
			set[r.Function] = true
		}
	}
	add(spec)
	if withPrevious {
		add(specObject(spec, "previous"))
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type functionOrigin struct {
	physical, host string
	open           bool
}

func allowedMethods(methods []string) (list []string, all bool) {
	set := map[string]bool{}
	for _, m := range methods {
		set[m] = true
	}
	for m := range set {
		if m == "*" || (m != "GET" && m != "HEAD" && m != "OPTIONS") {
			return allMethods, true
		}
	}
	if set["OPTIONS"] {
		return []string{"GET", "HEAD", "OPTIONS"}, false
	}
	return []string{"GET", "HEAD"}, false
}

type distributionInputs struct {
	certificateARN, region, oacS3, oacLambda string
	origins                                  []functionOrigin
	routeFunctionARN, reference              string
	enabled                                  bool
	currentWebACL                            string
}

type jsonMap = map[string]any

func methodList(items []string) jsonMap { return jsonMap{"Quantity": len(items), "Items": items} }

func zeroOrigin() jsonMap {
	return jsonMap{"CustomHeaders": jsonMap{"Quantity": 0}, "OriginShield": jsonMap{"Enabled": false}, "ConnectionAttempts": 3, "ConnectionTimeout": 10}
}

func zeroBehavior() jsonMap {
	return jsonMap{
		"TrustedSigners": jsonMap{"Enabled": false, "Quantity": 0}, "TrustedKeyGroups": jsonMap{"Enabled": false, "Quantity": 0},
		"LambdaFunctionAssociations": jsonMap{"Quantity": 0}, "FunctionAssociations": jsonMap{"Quantity": 0},
		"SmoothStreaming": false, "FieldLevelEncryptionId": "", "GrpcConfig": jsonMap{"Enabled": false},
	}
}

func overlay(base jsonMap, over ...jsonMap) jsonMap {
	out := jsonMap{}
	for _, m := range append([]jsonMap{base}, over...) {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func parseJSONMap(text string) (jsonMap, error) {
	var out jsonMap
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("null is not an object")
	}
	return out, nil
}

func withOriginDefaults(origin jsonMap) jsonMap {
	out := overlay(zeroOrigin(), origin)
	if s3cfg, ok := origin["S3OriginConfig"].(jsonMap); ok {
		out["S3OriginConfig"] = overlay(jsonMap{"OriginReadTimeout": 30}, s3cfg)
	}
	if custom, ok := origin["CustomOriginConfig"].(jsonMap); ok {
		out["CustomOriginConfig"] = overlay(jsonMap{"OriginReadTimeout": 30, "OriginKeepaliveTimeout": 5, "IpAddressType": "ipv4"}, custom)
	}
	return out
}

func notEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func webACLOf(spec cdnSpec, input distributionInputs) string {
	wanted, ok := spec.Options["web_acl"]
	if ok && wanted == "true" {
		return input.currentWebACL
	}
	return wanted
}

func buildDistributionConfig(spec cdnSpec, input distributionInputs) (types.DistributionConfig, error) {
	originPath := ""
	if spec.Path != "" {
		originPath = "/" + strings.TrimSuffix(spec.Path, "/")
	}
	var origins []jsonMap
	if spec.Bucket != "" {
		origins = append(origins, overlay(jsonMap{
			"Id": siteOriginID, "DomainName": fmt.Sprintf("%s.s3.%s.amazonaws.com", spec.Bucket, input.region), "OriginPath": originPath,
			"S3OriginConfig": jsonMap{"OriginAccessIdentity": "", "OriginReadTimeout": 30}, "OriginAccessControlId": notEmpty(input.oacS3),
		}, zeroOrigin()))
	}
	for _, origin := range input.origins {
		origins = append(origins, overlay(jsonMap{
			"Id": originIDOf(origin.physical), "DomainName": origin.host, "OriginPath": "",
			"CustomOriginConfig": jsonMap{
				"HTTPPort": 80, "HTTPSPort": 443, "OriginProtocolPolicy": "https-only",
				"OriginSslProtocols": jsonMap{"Quantity": 1, "Items": []string{"TLSv1.2"}}, "OriginReadTimeout": 30, "OriginKeepaliveTimeout": 5, "IpAddressType": "ipv4",
			},
			"OriginAccessControlId": notEmpty(lambdaOAC(origin, input.oacLambda)),
		}, zeroOrigin()))
	}
	for _, item := range spec.Attached {
		origin, err := parseJSONMap(item.Origin)
		if err != nil {
			return types.DistributionConfig{}, fmt.Errorf("The attached origin %q is not valid JSON: %w", item.ID, err)
		}
		origins = append(origins, withOriginDefaults(origin))
	}

	toFunction := jsonMap{"CachePolicyId": cachingDisabled, "OriginRequestPolicyId": allViewerExceptHost, "Compress": true}
	headersPolicy := jsonMap{}
	if id := spec.Options["response_headers_policy"]; id != "" {
		headersPolicy["ResponseHeadersPolicyId"] = id
	}
	viewerPolicy := func(all bool) string {
		if all {
			return "https-only"
		}
		return "redirect-to-https"
	}
	cached := methodList([]string{"GET", "HEAD"})
	var behaviors []jsonMap
	for _, behavior := range spec.Behaviors {
		methods, all := allowedMethods(behavior.Methods)
		behaviors = append(behaviors, overlay(jsonMap{
			"PathPattern": behavior.Pattern, "TargetOriginId": originIDOf(behavior.Function),
			"AllowedMethods":       overlay(methodList(methods), jsonMap{"CachedMethods": cached}),
			"ViewerProtocolPolicy": viewerPolicy(all),
		}, zeroBehavior(), toFunction, headersPolicy))
	}
	var attachedBehaviors []attachedBehavior
	for _, item := range spec.Attached {
		attachedBehaviors = append(attachedBehaviors, item.Behavior...)
	}
	sort.SliceStable(attachedBehaviors, func(i, j int) bool { return attachedBehaviors[i].Position < attachedBehaviors[j].Position })
	for _, b := range attachedBehaviors {
		parsed, err := parseJSONMap(b.Behavior)
		if err != nil {
			return types.DistributionConfig{}, fmt.Errorf("The attached behavior %q is not valid JSON: %w", b.PathPattern, err)
		}
		behaviors = append(behaviors, overlay(zeroBehavior(), parsed))
	}

	var routed []string
	for _, route := range spec.MethodRoutes {
		routed = append(routed, route.Method)
	}
	defaultMethods, defaultAll := allMethods, true
	if len(routed) > 0 {
		defaultMethods, defaultAll = allowedMethods(routed)
	}
	var defaultBehavior jsonMap
	if spec.Bucket != "" {
		defaultBehavior = overlay(jsonMap{
			"TargetOriginId": siteOriginID, "ViewerProtocolPolicy": "redirect-to-https",
			"AllowedMethods": overlay(methodList([]string{"GET", "HEAD"}), jsonMap{"CachedMethods": cached}),
			"CachePolicyId":  cachingOptimized, "Compress": true,
		}, zeroBehavior(), headersPolicy)
	} else {
		target := ""
		if len(input.origins) > 0 {
			target = input.origins[0].physical
			for _, o := range input.origins {
				target = min(target, o.physical)
			}
		}
		defaultBehavior = overlay(jsonMap{
			// Unmatched paths go to the first function, which answers 404.
			"TargetOriginId": originIDOf(target), "AllowedMethods": overlay(methodList(defaultMethods), jsonMap{"CachedMethods": cached}),
			"ViewerProtocolPolicy": viewerPolicy(defaultAll),
		}, zeroBehavior(), toFunction, headersPolicy)
		if input.routeFunctionARN != "" {
			defaultBehavior["FunctionAssociations"] = jsonMap{"Quantity": 1, "Items": []jsonMap{{"EventType": "viewer-request", "FunctionARN": input.routeFunctionARN}}}
		}
	}

	defaultRoot := "index.html"
	if spec.Bucket == "" {
		defaultRoot = ""
	}
	if v, ok := spec.Options["default_root_object"]; ok {
		defaultRoot = v
	}
	priceClass := "PriceClass_All"
	if v, ok := spec.Options["price_class"]; ok {
		priceClass = v
	}
	document := jsonMap{
		"CallerReference": input.reference, "Comment": "cloudgear: " + spec.Domain, "Enabled": input.enabled,
		"Aliases": jsonMap{"Quantity": 1, "Items": []string{spec.Domain}}, "DefaultRootObject": defaultRoot, "PriceClass": priceClass,
		"Logging":              jsonMap{"Enabled": false, "IncludeCookies": false, "Bucket": "", "Prefix": ""},
		"Restrictions":         jsonMap{"GeoRestriction": jsonMap{"RestrictionType": "none", "Quantity": 0}},
		"CustomErrorResponses": jsonMap{"Quantity": 0}, "OriginGroups": jsonMap{"Quantity": 0},
		"WebACLId": webACLOf(spec, input), "HttpVersion": "http2and3", "IsIPV6Enabled": true,
		"Origins": jsonMap{"Quantity": len(origins), "Items": origins}, "DefaultCacheBehavior": defaultBehavior,
		"CacheBehaviors":    jsonMap{"Quantity": len(behaviors), "Items": behaviors},
		"ViewerCertificate": jsonMap{"ACMCertificateArn": input.certificateARN, "SSLSupportMethod": "sni-only", "MinimumProtocolVersion": "TLSv1.2_2021"},
	}
	data, err := json.Marshal(document)
	if err != nil {
		return types.DistributionConfig{}, err
	}
	var built types.DistributionConfig
	if err := json.Unmarshal(data, &built); err != nil {
		return types.DistributionConfig{}, err
	}
	return built, nil
}

// Mirrors `{ ...current, ...built }`.
func mergeConfig(current, built types.DistributionConfig) types.DistributionConfig {
	merged := current
	merged.CallerReference = built.CallerReference
	merged.Comment, merged.Enabled, merged.Aliases = built.Comment, built.Enabled, built.Aliases
	merged.DefaultRootObject, merged.PriceClass, merged.Logging = built.DefaultRootObject, built.PriceClass, built.Logging
	merged.Restrictions, merged.CustomErrorResponses, merged.OriginGroups = built.Restrictions, built.CustomErrorResponses, built.OriginGroups
	merged.WebACLId, merged.HttpVersion, merged.IsIPV6Enabled = built.WebACLId, built.HttpVersion, built.IsIPV6Enabled
	merged.Origins, merged.DefaultCacheBehavior, merged.CacheBehaviors = built.Origins, built.DefaultCacheBehavior, built.CacheBehaviors
	merged.ViewerCertificate = built.ViewerCertificate
	return merged
}

func invalidateDistribution(ctx context.Context, client CloudFrontAPI, distributionID string, paths []string) (string, error) {
	out, err := client.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
		DistributionId: &distributionID,
		InvalidationBatch: &types.InvalidationBatch{
			CallerReference: awssdk.String(fmt.Sprintf("cloudgear-%d", time.Now().UnixMilli())),
			Paths:           &types.Paths{Quantity: awssdk.Int32(int32(len(paths))), Items: paths},
		},
	})
	if err != nil {
		return "", err
	}
	if out.Invalidation == nil {
		return "", nil
	}
	return awssdk.ToString(out.Invalidation.Id), nil
}

type cloudFrontDriver struct{ c *clients }

func distributionTag(domain string) string {
	sum := sha256.Sum256([]byte(domain))
	return hex.EncodeToString(sum[:])[:12]
}

func lambdaOAC(origin functionOrigin, oac string) string {
	if origin.open {
		return ""
	}
	return oac
}

func signedOrigins(origins []functionOrigin) []functionOrigin {
	var out []functionOrigin
	for _, o := range origins {
		if !o.open {
			out = append(out, o)
		}
	}
	return out
}

func (d cloudFrontDriver) functionOrigins(entry plan.DesiredEntry, spec jsonx.Object, dc apply.DriverContext) ([]functionOrigin, error) {
	var origins []functionOrigin
	open := map[string]bool{}
	for _, name := range parseCDNSpec(spec).OpenFunctions {
		open[name] = true
	}
	for _, name := range cdnServedFunctions(spec, false) {
		url_ := ""
		for _, key := range entry.Deps {
			if e, ok := dc.Entry(key); ok && e.Type == "@aws.Lambda" && e.PhysicalName == name {
				url_ = specString(e.Outputs, "url")
				break
			}
		}
		if url_ == "" {
			return nil, fmt.Errorf(`Function "%s" has no URL yet; apply it first`, name)
		}
		parsed, err := url.Parse(url_)
		if err != nil {
			return nil, err
		}
		origins = append(origins, functionOrigin{physical: name, host: parsed.Host, open: open[name]})
	}
	return origins, nil
}

func (d cloudFrontDriver) ensureOAC(ctx context.Context, label string, originType types.OriginAccessControlOriginTypes, known string) (string, error) {
	if known != "" {
		return known, nil
	}
	api := d.c.cloudfront()
	name := fitName(label, 64)
	created, err := api.CreateOriginAccessControl(ctx, &cloudfront.CreateOriginAccessControlInput{OriginAccessControlConfig: &types.OriginAccessControlConfig{
		Name: &name, Description: awssdk.String("Managed by cloudgear"), SigningProtocol: types.OriginAccessControlSigningProtocolsSigv4,
		SigningBehavior: types.OriginAccessControlSigningBehaviorsAlways, OriginAccessControlOriginType: originType,
	}})
	if err == nil {
		return awssdk.ToString(created.OriginAccessControl.Id), nil
	}
	if !isCode(err, "OriginAccessControlAlreadyExists") {
		return "", err
	}
	var marker *string
	for {
		list, listErr := api.ListOriginAccessControls(ctx, &cloudfront.ListOriginAccessControlsInput{Marker: marker})
		if listErr != nil {
			return "", listErr
		}
		if list.OriginAccessControlList == nil {
			return "", err
		}
		for _, item := range list.OriginAccessControlList.Items {
			if awssdk.ToString(item.Name) == name {
				return awssdk.ToString(item.Id), nil
			}
		}
		if !awssdk.ToBool(list.OriginAccessControlList.IsTruncated) {
			return "", err
		}
		marker = list.OriginAccessControlList.NextMarker
	}
}

func (d cloudFrontDriver) readBucketPolicy(ctx context.Context, bucket, region string) (jsonx.Object, []jsonx.Value, error) {
	out, err := d.c.bucketPolicies(region).GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{Bucket: &bucket})
	if err != nil {
		if isCode(err, "NoSuchBucketPolicy") {
			return jsonx.Object{}.Set("Version", jsonx.String("2012-10-17")).Set("Statement", jsonx.Array{}), nil, nil
		}
		return nil, nil, err
	}
	parsed, err := jsonx.Parse(awssdk.ToString(out.Policy))
	if err != nil {
		return nil, nil, err
	}
	policy, _ := parsed.(jsonx.Object)
	var statements []jsonx.Value
	switch s := policy.MustGet("Statement").(type) {
	case jsonx.Array:
		statements = s
	case nil:
		statements = nil
	default:
		statements = []jsonx.Value{s}
	}
	return policy, statements, nil
}

func sidOf(statement jsonx.Value) string {
	o, _ := statement.(jsonx.Object)
	return specString(o, "Sid")
}

func withoutSid(statements []jsonx.Value, prefix string) []jsonx.Value {
	kept := []jsonx.Value{}
	for _, s := range statements {
		if !strings.HasPrefix(sidOf(s), prefix) {
			kept = append(kept, s)
		}
	}
	return kept
}

func (d cloudFrontDriver) putBucketStatements(ctx context.Context, spec cdnSpec, distributionArn string) error {
	policy, statements, err := d.readBucketPolicy(ctx, spec.Bucket, spec.BucketRegion)
	if err != nil {
		return err
	}
	id := distributionTag(spec.Domain)
	if err := assertS3BucketName(spec.Bucket); err != nil {
		return err
	}
	kept := withoutSid(statements, "cloudgear-cdn-"+id)
	// Grants read only; earlier ListBucket grants are dropped.
	kept = append(kept, jsonx.Object{}.
		Set("Sid", jsonx.String("cloudgear-cdn-"+id+"-read")).
		Set("Effect", jsonx.String("Allow")).
		Set("Principal", jsonx.Object{}.Set("Service", jsonx.String(cloudFrontPrincipal))).
		Set("Action", jsonx.String("s3:GetObject")).
		Set("Resource", jsonx.String(fmt.Sprintf("arn:aws:s3:::%s/%s*", spec.Bucket, spec.Path))).
		Set("Condition", jsonx.Object{}.Set("StringEquals", jsonx.Object{}.Set("AWS:SourceArn", jsonx.String(distributionArn)))))
	_, err = d.c.bucketPolicies(spec.BucketRegion).PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: &spec.Bucket, Policy: awssdk.String(jsonx.MarshalCompact(policy.Set("Statement", jsonx.Array(kept))))})
	return err
}

func (d cloudFrontDriver) removeBucketStatements(ctx context.Context, spec cdnSpec) error {
	policy, statements, err := d.readBucketPolicy(ctx, spec.Bucket, spec.BucketRegion)
	if err != nil {
		return err
	}
	kept := withoutSid(statements, "cloudgear-cdn-"+distributionTag(spec.Domain))
	if len(kept) == len(statements) {
		return nil
	}
	api := d.c.bucketPolicies(spec.BucketRegion)
	if len(kept) == 0 {
		_, err = api.DeleteBucketPolicy(ctx, &s3.DeleteBucketPolicyInput{Bucket: &spec.Bucket})
		return err
	}
	_, err = api.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: &spec.Bucket, Policy: awssdk.String(jsonx.MarshalCompact(policy.Set("Statement", jsonx.Array(kept))))})
	return err
}

func (d cloudFrontDriver) allowDistribution(ctx context.Context, functionName, domain, distributionArn string) error {
	type permission struct {
		kind  string
		input lambda.AddPermissionInput
	}
	permissions := []permission{
		{"url", lambda.AddPermissionInput{Action: awssdk.String("lambda:InvokeFunctionUrl"), FunctionUrlAuthType: "AWS_IAM"}},
		{"invoke", lambda.AddPermissionInput{Action: awssdk.String("lambda:InvokeFunction"), InvokedViaFunctionUrl: awssdk.Bool(true)}},
	}
	api := d.c.lambda()
	for _, p := range permissions {
		statementID := fmt.Sprintf("cloudgear-cdn-%s-%s", distributionTag(domain), p.kind)
		grant := func() error {
			in := p.input
			in.FunctionName, in.StatementId, in.Principal, in.SourceArn = &functionName, &statementID, awssdk.String(cloudFrontPrincipal), &distributionArn
			_, err := api.AddPermission(ctx, &in)
			return err
		}
		err := grant()
		if err == nil {
			continue
		}
		if !isStatementExists(err) {
			return err
		}
		granted, err := apiGatewayDriver{d.c}.grantsSource(ctx, functionName, statementID, distributionArn)
		if err != nil {
			return err
		}
		if granted {
			continue
		}
		if err := d.removeStatement(ctx, functionName, statementID); err != nil {
			return err
		}
		if err := grant(); err != nil {
			return err
		}
	}
	return nil
}

func (d cloudFrontDriver) removeStatement(ctx context.Context, functionName, statementID string) error {
	_, err := d.c.lambda().RemovePermission(ctx, &lambda.RemovePermissionInput{FunctionName: &functionName, StatementId: &statementID})
	return ignoreCode(err, "ResourceNotFoundException")
}

func (d cloudFrontDriver) revokeDistribution(ctx context.Context, functionName, domain string) error {
	for _, kind := range []string{"url", "invoke"} {
		if err := d.removeStatement(ctx, functionName, fmt.Sprintf("cloudgear-cdn-%s-%s", distributionTag(domain), kind)); err != nil {
			return err
		}
	}
	return nil
}

// Empty when the function does not exist.
func (d cloudFrontDriver) routeFunctionETag(ctx context.Context, name string) (string, error) {
	out, err := d.c.cloudfront().DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: &name, Stage: types.FunctionStageDevelopment})
	if err != nil {
		if isCode(err, "NoSuchFunctionExists") {
			return "", nil
		}
		return "", err
	}
	return awssdk.ToString(out.ETag), nil
}

func (d cloudFrontDriver) publishRouteFunction(ctx context.Context, spec cdnSpec, outputs *apply.Outputs) (string, error) {
	api := d.c.cloudfront()
	name := fitName(fmt.Sprintf("cloudgear-%s-routes", distributionTag(spec.Domain)), 64)
	source, err := routeFunctionCode(spec.MethodRoutes)
	if err != nil {
		return "", err
	}
	code := []byte(source)
	if len(code) > maxRouteFunctionSize {
		return "", fmt.Errorf("The routing function for %s is %d bytes; CloudFront Functions allow %d. Serve fewer routes through the CDN", spec.Domain, len(code), maxRouteFunctionSize)
	}
	functionConfig := &types.FunctionConfig{Comment: awssdk.String("cloudgear: " + spec.Domain), Runtime: types.FunctionRuntimeCloudfrontJs20}
	update := func(etag string) error {
		_, err := api.UpdateFunction(ctx, &cloudfront.UpdateFunctionInput{Name: &name, IfMatch: &etag, FunctionConfig: functionConfig, FunctionCode: code})
		return err
	}
	etag := ""
	if specString(*outputs, "route_function") != "" {
		if etag, err = d.routeFunctionETag(ctx, name); err != nil {
			return "", err
		}
	}
	if etag != "" {
		if err := update(etag); err != nil {
			return "", err
		}
	} else if _, err := api.CreateFunction(ctx, &cloudfront.CreateFunctionInput{Name: &name, FunctionConfig: functionConfig, FunctionCode: code}); err != nil {
		if !isCode(err, "FunctionAlreadyExists") {
			return "", err
		}
		if etag, err = d.routeFunctionETag(ctx, name); err != nil {
			return "", err
		}
		if err := update(etag); err != nil {
			return "", err
		}
	}
	*outputs = outputs.Set("route_function", jsonx.String(name))
	if etag, err = d.routeFunctionETag(ctx, name); err != nil {
		return "", err
	}
	published, err := api.PublishFunction(ctx, &cloudfront.PublishFunctionInput{Name: &name, IfMatch: &etag})
	if err != nil {
		return "", err
	}
	if published.FunctionSummary == nil || published.FunctionSummary.FunctionMetadata == nil {
		return "", fmt.Errorf("CloudFront returned no ARN for the routing function %s", name)
	}
	return awssdk.ToString(published.FunctionSummary.FunctionMetadata.FunctionARN), nil
}

func (d cloudFrontDriver) removeRouteFunction(ctx context.Context, name string) error {
	api := d.c.cloudfront()
	described, err := api.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: &name, Stage: types.FunctionStageDevelopment})
	if err == nil {
		_, err = api.DeleteFunction(ctx, &cloudfront.DeleteFunctionInput{Name: &name, IfMatch: described.ETag})
	}
	return ignoreCode(err, "NoSuchFunctionExists")
}

func (d cloudFrontDriver) waitDeployed(ctx context.Context, id string) (bool, error) {
	for attempt := 0; attempt < deployAttempts; attempt++ {
		out, err := d.c.cloudfront().GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: &id})
		if err != nil {
			return false, err
		}
		if out.Distribution != nil && awssdk.ToString(out.Distribution.Status) == "Deployed" {
			return true, nil
		}
		if err := d.c.sleep(ctx, pollInterval); err != nil {
			return false, err
		}
	}
	d.c.logf(fmt.Sprintf("distribution %s is still deploying; it will finish on its own", id))
	return false, nil
}

// Safe to rerun after a failure.
func (d cloudFrontDriver) converge(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, outputs *apply.Outputs) error {
	spec := parseCDNSpec(entry.Spec)
	api := d.c.cloudfront()
	certificate, _ := dc.Entry(state.Key("@aws.Certificate", spec.certificateDomain()))
	certificateArn := specString(certificate.Outputs, "arn")
	if certificateArn == "" {
		return fmt.Errorf("Certificate for %s is not issued yet", spec.certificateDomain())
	}

	// Fail if the name points at a foreign distribution.
	zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
	if err != nil {
		return err
	}
	record, err := zone.Get(ctx, spec.Domain, "CNAME")
	if err != nil {
		return err
	}
	if record != nil && !(specString(*outputs, "domain_name") != "" && dns.SameTarget(first(record.Values), specString(*outputs, "domain_name"))) {
		return fmt.Errorf("DNS record %s already exists (CNAME %s); remove it or serve the site from another name", spec.Domain, first(record.Values))
	}

	origins, err := d.functionOrigins(entry, entry.Spec, dc)
	if err != nil {
		return err
	}
	d.c.logf("creating origin access controls")
	if spec.Bucket != "" {
		id, err := d.ensureOAC(ctx, fmt.Sprintf("cloudgear-%s-s3", spec.Domain), types.OriginAccessControlOriginTypesS3, specString(*outputs, "oac_s3"))
		if err != nil {
			return err
		}
		*outputs = outputs.Set("oac_s3", jsonx.String(id))
	}
	if len(signedOrigins(origins)) > 0 {
		id, err := d.ensureOAC(ctx, fmt.Sprintf("cloudgear-%s-lambda", spec.Domain), types.OriginAccessControlOriginTypesLambda, specString(*outputs, "oac_lambda"))
		if err != nil {
			return err
		}
		*outputs = outputs.Set("oac_lambda", jsonx.String(id))
	}
	routeFunctionArn := ""
	if len(spec.MethodRoutes) > 0 {
		d.c.logf("publishing the routing function")
		if routeFunctionArn, err = d.publishRouteFunction(ctx, spec, outputs); err != nil {
			return err
		}
	}

	build := func(reference string, currentWebACL string) (types.DistributionConfig, error) {
		if spec.Options["web_acl"] == "true" && currentWebACL == "" {
			d.c.logf(fmt.Sprintf("warning: %s has no web ACL; webAcl: true only keeps an existing one, so set webAcl to a WAFv2 ARN to attach one", spec.Domain))
		}
		region := spec.BucketRegion
		if region == "" {
			region = d.c.region
		}
		return buildDistributionConfig(spec, distributionInputs{
			certificateARN: certificateArn, region: region, oacS3: specString(*outputs, "oac_s3"), oacLambda: specString(*outputs, "oac_lambda"),
			origins: origins, routeFunctionARN: routeFunctionArn, reference: reference, enabled: true, currentWebACL: currentWebACL,
		})
	}

	if specString(*outputs, "id") == "" {
		d.c.logf("creating the distribution for " + spec.Domain)
		built, err := build(fmt.Sprintf("cloudgear-%s-%d", distributionTag(spec.Domain), time.Now().UnixMilli()), "")
		if err != nil {
			return err
		}
		var created *types.Distribution
		if d.c.tagger != nil {
			var items []types.Tag
			for _, tag := range d.c.tagger(spec.Domain) {
				items = append(items, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
			}
			out, err := api.CreateDistributionWithTags(ctx, &cloudfront.CreateDistributionWithTagsInput{DistributionConfigWithTags: &types.DistributionConfigWithTags{DistributionConfig: &built, Tags: &types.Tags{Items: items}}})
			if err != nil {
				return err
			}
			created = out.Distribution
		} else {
			out, err := api.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: &built})
			if err != nil {
				return err
			}
			created = out.Distribution
		}
		domainName := awssdk.ToString(created.DomainName)
		*outputs = outputs.Set("id", jsonx.String(awssdk.ToString(created.Id))).Set("arn", jsonx.String(awssdk.ToString(created.ARN))).
			Set("domain_name", jsonx.String(domainName)).Set("url", jsonx.String("https://"+domainName))
		d.c.logf(fmt.Sprintf("distribution %s will be served from %s", specString(*outputs, "id"), domainName))
	} else {
		id := specString(*outputs, "id")
		d.c.logf("updating distribution " + id)
		current, err := api.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &id})
		if err != nil {
			return err
		}
		built, err := build(awssdk.ToString(current.DistributionConfig.CallerReference), awssdk.ToString(current.DistributionConfig.WebACLId))
		if err != nil {
			return err
		}
		merged := mergeConfig(*current.DistributionConfig, built)
		if _, err := api.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: &id, IfMatch: current.ETag, DistributionConfig: &merged}); err != nil {
			return err
		}
	}

	arn := specString(*outputs, "arn")
	if spec.Bucket != "" {
		d.c.logf(fmt.Sprintf("allowing the distribution to read %s", spec.Bucket))
		if err := d.putBucketStatements(ctx, spec, arn); err != nil {
			return err
		}
	}
	if len(origins) > 0 {
		d.c.logf(fmt.Sprintf("allowing the distribution to call %d function(s)", len(signedOrigins(origins))))
		for _, origin := range signedOrigins(origins) {
			if err := d.allowDistribution(ctx, origin.physical, spec.Domain, arn); err != nil {
				return err
			}
		}
	}
	domainName := specString(*outputs, "domain_name")
	d.c.logf(fmt.Sprintf("pointing %s at %s", spec.Domain, domainName))
	if err := zone.Upsert(ctx, dns.Record{Name: spec.Domain, Type: "CNAME", Values: []string{domainName}, TTL: 300}); err != nil {
		return err
	}
	d.c.logf("waiting for the distribution to deploy")
	deployed, err := d.waitDeployed(ctx, specString(*outputs, "id"))
	if err != nil {
		return err
	}
	status := "InProgress"
	if deployed {
		status = "Deployed"
		d.c.logf(spec.Domain + " is live")
	}
	*outputs = outputs.Set("status", jsonx.String(status))
	return nil
}

func (d cloudFrontDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	outputs := apply.Outputs{}
	if err := d.converge(ctx, entry, dc, &outputs); err != nil {
		for _, key := range []string{"id", "oac_s3", "oac_lambda", "route_function"} {
			if specString(outputs, key) != "" {
				return nil, &apply.PartialError{Cause: err, Outputs: outputs}
			}
		}
		return nil, err
	}
	return outputs, nil
}

func (d cloudFrontDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	outputs := append(apply.Outputs{}, current.Outputs...)
	spec := parseCDNSpec(entry.Spec)
	before := cdnServedFunctions(current.Spec, true)
	partial := func(err error) (apply.Outputs, error) {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	if err := d.converge(ctx, entry, dc, &outputs); err != nil {
		return partial(err)
	}
	stillServed := cdnServedFunctions(entry.Spec, false)
	for _, gone := range before {
		if !contains(stillServed, gone) {
			if err := d.revokeDistribution(ctx, gone, spec.Domain); err != nil {
				return partial(err)
			}
		}
	}
	if len(stillServed) == 0 && specString(outputs, "oac_lambda") != "" {
		if err := d.deleteOAC(ctx, specString(outputs, "oac_lambda")); err != nil {
			return partial(err)
		}
		outputs = outputs.Set("oac_lambda", jsonx.String(""))
	}
	if len(spec.MethodRoutes) == 0 && specString(outputs, "route_function") != "" {
		if err := d.removeRouteFunction(ctx, specString(outputs, "route_function")); err != nil {
			return partial(err)
		}
		outputs = outputs.Set("route_function", jsonx.String(""))
	}
	return outputs, nil
}

func (d cloudFrontDriver) deleteOAC(ctx context.Context, id string) error {
	api := d.c.cloudfront()
	var etag *string
	got, err := api.GetOriginAccessControl(ctx, &cloudfront.GetOriginAccessControlInput{Id: &id})
	if err != nil {
		if !isCode(err, "NoSuchOriginAccessControl") {
			return err
		}
	} else {
		etag = got.ETag
	}
	_, err = api.DeleteOriginAccessControl(ctx, &cloudfront.DeleteOriginAccessControlInput{Id: &id, IfMatch: etag})
	return ignoreCode(err, "NoSuchOriginAccessControl")
}

func (d cloudFrontDriver) removeDistribution(ctx context.Context, id string) error {
	api := d.c.cloudfront()
	current, err := api.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &id})
	if err != nil {
		return ignoreCode(err, "NoSuchDistribution")
	}
	if awssdk.ToBool(current.DistributionConfig.Enabled) {
		disabled := *current.DistributionConfig
		disabled.Enabled = awssdk.Bool(false)
		if _, err := api.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: &id, IfMatch: current.ETag, DistributionConfig: &disabled}); err != nil {
			return ignoreCode(err, "NoSuchDistribution")
		}
	}
	// Deletion waits for disabling to propagate; the ETag may change.
	deployed, err := d.waitDeployed(ctx, id)
	if err != nil {
		return err
	}
	if !deployed {
		return fmt.Errorf("Distribution %s is still being disabled; run apply again in a few minutes", id)
	}
	fresh, err := api.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &id})
	if err != nil {
		return ignoreCode(err, "NoSuchDistribution")
	}
	_, err = api.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: &id, IfMatch: fresh.ETag})
	return ignoreCode(err, "NoSuchDistribution")
}

func (d cloudFrontDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	spec := parseCDNSpec(current.Spec)
	domain := spec.Domain
	if domain == "" {
		domain = current.Name
	}
	// Remove the record only while it points at this distribution.
	domainName := specString(current.Outputs, "domain_name")
	if domainName != "" && spec.DNSProvider != "" && spec.DNSZone != "" {
		zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
		if err != nil {
			return err
		}
		record, err := zone.Get(ctx, domain, "CNAME")
		if err != nil {
			return err
		}
		if record != nil && dns.SameTarget(first(record.Values), domainName) {
			if err := zone.Remove(ctx, domain, "CNAME"); err != nil {
				return err
			}
		}
	}
	if id := specString(current.Outputs, "id"); id != "" {
		if err := d.removeDistribution(ctx, id); err != nil {
			return err
		}
	}
	// A found access control may serve other distributions.
	oacS3 := specString(current.Outputs, "oac_s3")
	if specString(current.Outputs, "oac_s3_adopted") != "" {
		oacS3 = ""
	}
	for _, oac := range []string{oacS3, specString(current.Outputs, "oac_lambda")} {
		if oac != "" {
			if err := d.deleteOAC(ctx, oac); err != nil {
				return err
			}
		}
	}
	if name := specString(current.Outputs, "route_function"); name != "" {
		if err := d.removeRouteFunction(ctx, name); err != nil {
			return err
		}
	}
	for _, fn := range cdnServedFunctions(current.Spec, true) {
		if err := d.revokeDistribution(ctx, fn, domain); err != nil {
			return err
		}
	}
	if spec.Bucket != "" {
		return d.removeBucketStatements(ctx, spec)
	}
	return nil
}
