package aws

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func siteSpec() cdnSpec { return parseCDNSpec(siteCDN().Spec) }

func TestIsSiteOriginTellsTheRestEndpointFromTheWebsiteOne(t *testing.T) {
	spec := siteSpec()
	for domain, want := range map[string]bool{
		"site-bucket.s3.eu-west-1.amazonaws.com":         true,
		"site-bucket.s3.amazonaws.com":                   true,
		"site-bucket.s3-website-eu-west-1.amazonaws.com": false,
		"site-bucket.s3.website.eu-west-1.amazonaws.com": false,
		"site-bucket-two.s3.eu-west-1.amazonaws.com":     false,
		"other.example.com":                              false,
	} {
		if got := isSiteOrigin(jsonMap{"DomainName": domain}, spec); got != want {
			t.Errorf("%s: got %v", domain, got)
		}
	}
	if isSiteOrigin(jsonMap{"DomainName": "site-bucket.s3.amazonaws.com"}, parseCDNSpec(apiCDN().Spec)) {
		t.Error("a function distribution has no site origin")
	}
}

func liveConfig() jsonMap {
	return jsonMap{
		"Origins": map[string]any{"Items": []any{
			map[string]any{"Id": "cloudgear-fn-app", "DomainName": "x.lambda-url.eu-west-1.on.aws"},
			map[string]any{"Id": "S3-site", "DomainName": "site-bucket.s3.eu-west-1.amazonaws.com"},
			map[string]any{"Id": "media", "DomainName": "media.example.net"},
		}},
		"CacheBehaviors": map[string]any{"Quantity": float64(2), "Items": []any{
			map[string]any{"PathPattern": "/m/*", "TargetOriginId": "media"},
			map[string]any{"PathPattern": "/items/*", "TargetOriginId": "cloudgear-fn-app"},
		}},
	}
}

func TestAttachedOfKeepsOnlyOriginsCloudgearDoesNotBuild(t *testing.T) {
	got := attachedOf(liveConfig(), siteSpec())
	if len(got) != 1 || got[0].ID != "media" || len(got[0].Behavior) != 1 || got[0].Behavior[0].PathPattern != "/m/*" || got[0].Behavior[0].Position != 0 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[0].Origin, "media.example.net") {
		t.Fatal(got[0].Origin)
	}
}

func TestAttachedOfKeepsASiteBucketOriginThatOtherPathsReach(t *testing.T) {
	config := liveConfig()
	config["CacheBehaviors"] = map[string]any{"Items": []any{map[string]any{"PathPattern": "/raw/*", "TargetOriginId": "S3-site"}}}
	ids := []string{}
	for _, a := range attachedOf(config, siteSpec()) {
		ids = append(ids, a.ID)
	}
	if strings.Join(ids, ",") != "S3-site,media" && strings.Join(ids, ",") != "media,S3-site" {
		t.Fatal(ids)
	}
}

func TestManagedViewIgnoresTheSiteOriginIdAndHttpVersion(t *testing.T) {
	a := jsonMap{"Origins": map[string]any{"Items": []any{map[string]any{"Id": "S3-site", "DomainName": "d"}}}, "HttpVersion": "http2", "Comment": "x"}
	b := jsonMap{"Origins": map[string]any{"Items": []any{map[string]any{"Id": "cloudgear-site", "DomainName": "d"}}}, "HttpVersion": "http3", "Comment": "y"}
	if viewText(managedView(a, "S3-site")) != viewText(managedView(b, "cloudgear-site")) {
		t.Fatal("views differ")
	}
	b["DefaultRootObject"] = "other.html"
	if viewText(managedView(a, "S3-site")) == viewText(managedView(b, "cloudgear-site")) {
		t.Fatal("views equal despite a different root object")
	}
}

func listing(domain string) func(any) (any, error) {
	return func(any) (any, error) {
		return &cloudfront.ListDistributionsOutput{DistributionList: &cftypes.DistributionList{Items: []cftypes.DistributionSummary{
			{Id: s("E1"), ARN: s("arn:aws:cloudfront::123456789012:distribution/E1"), DomainName: s("d1.cloudfront.net"), Status: s("Deployed"), Aliases: &cftypes.Aliases{Items: []string{domain}}},
		}}}, nil
	}
}

func TestCloudFrontAdoptIsNilWhenNoDistributionAnswersToTheDomain(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["ListDistributions"] = listing("other.example.com")
	got, err := cloudFrontDriver{h.c}.Adopt(context.Background(), siteCDN(), cdnContext("cdn.example.com"), apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	wantCalls(t, h, "ListDistributions")
}

func TestCloudFrontAdoptKeepsAttachedOriginsAndNotesWhatApplyDrops(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["ListDistributions"] = listing("cdn.example.com")
	h.cloud.on["GetDistributionConfig"] = func(any) (any, error) {
		return &cloudfront.GetDistributionConfigOutput{DistributionConfig: &cftypes.DistributionConfig{
			DefaultRootObject:    s("home.html"),
			WebACLId:             s("arn:acl"),
			PriceClass:           cftypes.PriceClassPriceClass100,
			DefaultCacheBehavior: &cftypes.DefaultCacheBehavior{TargetOriginId: s("media"), ResponseHeadersPolicyId: s("live-policy")},
			Origins:              &cftypes.Origins{Items: []cftypes.Origin{{Id: s("media"), DomainName: s("media.example.net")}}},
			CacheBehaviors:       &cftypes.CacheBehaviors{Quantity: ptr(int32(1)), Items: []cftypes.CacheBehavior{{PathPattern: s("/m/*"), TargetOriginId: s("media")}}},
		}}, nil
	}
	got, err := cloudFrontDriver{h.c}.Adopt(context.Background(), siteCDN(), cdnContext("cdn.example.com"), apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	notes := strings.Join(got.Notes, "\n")
	for _, part := range []string{"web ACL (arn:acl) will be detached", `default root object is "home.html"`, "1 other origin(s) (media)", "price class (PriceClass_100)", "response headers policy (live-policy) will be removed"} {
		if !strings.Contains(notes, part) {
			t.Errorf("missing %q in\n%s", part, notes)
		}
	}
	if !strings.Contains(jsonx.MarshalCompact(got.Spec), `"attached":[{"id":"media"`) || outputsMap(got.Outputs)["id"] != "E1" {
		t.Fatalf("%s %v", jsonx.MarshalCompact(got.Spec), outputsMap(got.Outputs))
	}
	noWrites(t, h)
}

func TestCloudFrontAdoptRecognisesADistributionThatAlreadyMatches(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["ListDistributions"] = listing("cdn.example.com")
	built, err := buildDistributionConfig(siteSpec(), distributionInputs{certificateARN: edgeCertArn, region: "eu-west-1", oacS3: "OAC1", reference: "r", enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	h.cloud.on["GetDistributionConfig"] = func(any) (any, error) {
		return &cloudfront.GetDistributionConfigOutput{DistributionConfig: &built}, nil
	}
	got, err := cloudFrontDriver{h.c}.Adopt(context.Background(), siteCDN(), cdnContext("cdn.example.com"), apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "already matches the config") {
		t.Fatal(got.Notes)
	}
	if out := outputsMap(got.Outputs); out["oac_s3"] != "OAC1" || out["oac_s3_adopted"] != "true" {
		t.Fatal(out)
	}
}

func TestHeadersPolicyNotesNameEveryBehaviorThatLosesOne(t *testing.T) {
	behavior := func(pattern, policy string) any {
		return map[string]any{"PathPattern": pattern, "ResponseHeadersPolicyId": policy}
	}
	config := jsonMap{
		"DefaultCacheBehavior": map[string]any{"ResponseHeadersPolicyId": "a"},
		"CacheBehaviors":       map[string]any{"Items": []any{behavior("/items/*", "b"), behavior("/kept/*", "c"), behavior("/same/*", "new")}},
	}
	attached := []attachedOrigin{{ID: "x", Behavior: []attachedBehavior{{PathPattern: "/kept/*"}}}}
	notes := strings.Join(headersPolicyNotes(config, "new", attached), "\n")
	for _, part := range []string{"(a) will be replaced by new", "(b) on /items/* will be replaced by new"} {
		if !strings.Contains(notes, part) {
			t.Errorf("missing %q in\n%s", part, notes)
		}
	}
	if strings.Contains(notes, "/kept/") || strings.Contains(notes, "/same/") {
		t.Error(notes)
	}
	if got := headersPolicyNotes(config, "", nil); len(got) != 4 || !strings.Contains(got[0], "(a) will be removed") {
		t.Error(got)
	}
}

func TestCloudFrontAdoptByARNChecksTheAliases(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["GetDistribution"] = func(any) (any, error) {
		return &cloudfront.GetDistributionOutput{Distribution: &cftypes.Distribution{Id: s("E1"), DistributionConfig: &cftypes.DistributionConfig{Aliases: &cftypes.Aliases{Items: []string{"other.example.com"}}}}}, nil
	}
	_, err := cloudFrontDriver{h.c}.Adopt(context.Background(), siteCDN(), cdnContext("cdn.example.com"), apply.AdoptHint{ARN: "arn:aws:cloudfront::123456789012:distribution/E1"})
	wantError(t, err, "does not answer to cdn.example.com (its aliases: other.example.com)")
	_, err = cloudFrontDriver{h.c}.Adopt(context.Background(), siteCDN(), cdnContext("cdn.example.com"), apply.AdoptHint{ARN: "arn:aws:cloudfront::123456789012:origin-access-control/X"})
	wantError(t, err, "is not a CloudFront distribution ARN")
}
