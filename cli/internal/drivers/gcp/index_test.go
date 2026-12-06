package gcp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func TestLabelsFromMatchesTheTypeScriptOracle(t *testing.T) {
	tags := []Tag{{"cloudgear:managed-by", "cloudgear"}, {"cloudgear:author", "Jo Ann"}, {"Team", "A/B"}}
	got, err := labelsFrom(tags, "My Fn")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"cloudgear_managed-by": "cloudgear", "cloudgear_author": "jo_ann", "team": "a_b", "cloudgear_resource": "my_fn"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestLabelsFromRejectsCollisionsAndReservedNames(t *testing.T) {
	_, err := labelsFrom([]Tag{{"a b", "1"}, {"a_b", "2"}}, "r")
	if err == nil || err.Error() != `Tags "a b" and "a_b" both become the GCP label "a_b"; rename one` {
		t.Fatalf("got %v", err)
	}
	if _, err = labelsFrom([]Tag{{"1234", "x"}}, "r"); err == nil || !strings.Contains(err.Error(), "cannot become a GCP label") {
		t.Fatalf("got %v", err)
	}
	if _, err = labelsFrom([]Tag{{"google-x", "x"}}, "r"); err == nil || !strings.Contains(err.Error(), `reserves the "goog" prefix`) {
		t.Fatalf("got %v", err)
	}
}

func TestEdgeIDMatchesTheTypeScriptOracle(t *testing.T) {
	cases := map[[2]string]string{
		{"example.com", "-ip"}:           "cg-example-com-a379a6f6-ip",
		{"*.Example.com", "-https-rule"}: "cg-wildcard-example-com-47287a8f-https-rule",
		{"a-very-long-subdomain.of.some-really-long-domain-name-that-goes-on.example.org", "-https-rule"}: "cg-a-very-long-subdomain-of-some-really-lon-b37bb8e6-https-rule",
	}
	for in, want := range cases {
		if got := edgeID(in[0], in[1]); got != want {
			t.Errorf("edgeID(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestServiceAccountIDMatchesTheTypeScriptOracle(t *testing.T) {
	if got := serviceAccountIdFor("my-fn"); got != "cg-my-fn" {
		t.Fatal(got)
	}
	if got := serviceAccountIdFor("proj-a-really-long-function-name-that-exceeds-limits"); got != "cg-proj-a-really-long-f28cffab" {
		t.Fatal(got)
	}
}

func TestBaseTagsKeepsCloudgearTagsAhead(t *testing.T) {
	tags, err := baseTags("proj", "0.1.0", "prod", "Jo", map[string]string{"team": "core"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Tag{{"team", "core"}, {"cloudgear:managed-by", "cloudgear"}, {"cloudgear:version", "0.1.0"}, {"cloudgear:project", "proj"}, {"cloudgear:env", "prod"}, {"cloudgear:author", "Jo"}}
	if !reflect.DeepEqual(tags, want) {
		t.Fatalf("got %v", tags)
	}
	if _, err := baseTags("p", "1", "", "", map[string]string{"cloudgear:x": "1"}); err == nil || !strings.Contains(err.Error(), "is reserved") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveProjectPrecedence(t *testing.T) {
	deps := Deps{Getenv: func(k string) string {
		if k == "GOOGLE_CLOUD_PROJECT" {
			return "from-env"
		}
		return ""
	}, DefaultProject: func(context.Context) (string, error) { return "from-adc", nil }}
	if got, _ := resolveProject(context.Background(), deps, "from-option", "x"); got != "from-option" {
		t.Fatal(got)
	}
	if got, _ := resolveProject(context.Background(), deps, "", "x"); got != "from-env" {
		t.Fatal(got)
	}
	deps.Getenv = func(string) string { return "" }
	if got, _ := resolveProject(context.Background(), deps, "", "x"); got != "from-adc" {
		t.Fatal(got)
	}
	deps.DefaultProject = func(context.Context) (string, error) { return "", errors.New("no credentials") }
	_, err := resolveProject(context.Background(), deps, "", `Bucket "b"`)
	want := `Bucket "b" has no GCP project; set its project option, GOOGLE_CLOUD_PROJECT, or the project of your Application Default Credentials (gcloud config set project <id>) (looking it up failed: no credentials)`
	if err == nil || err.Error() != want {
		t.Fatalf("got %v", err)
	}
}

func TestDesiredGrants(t *testing.T) {
	permissions := jsonx.Array{
		jsonx.Object{{Key: "type", Value: jsonx.String("@gcp.GCS")}, {Key: "physical_name", Value: jsonx.String("b1")}, {Key: "path", Value: jsonx.String("uploads/")}, {Key: "actions", Value: jsonx.Array{jsonx.String("storage.objects.get"), jsonx.String("storage.objects.create")}}},
		jsonx.Object{{Key: "type", Value: jsonx.String("@aws.S3")}, {Key: "physical_name", Value: jsonx.String("other")}, {Key: "path", Value: jsonx.String("")}, {Key: "actions", Value: jsonx.Array{jsonx.String("s3:GetObject")}}},
		jsonx.Object{{Key: "type", Value: jsonx.String("@gcp.GCS")}, {Key: "physical_name", Value: jsonx.String("b0")}, {Key: "path", Value: jsonx.String("")}, {Key: "actions", Value: jsonx.Array{jsonx.String("storage.objects.delete")}}},
	}
	grants, err := desiredGrants(permissions)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, g := range grants {
		ids = append(ids, g.id())
	}
	want := []string{"b0|roles/storage.objectUser|", "b1|roles/storage.objectCreator|uploads/", "b1|roles/storage.objectViewer|uploads/"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("got %v", ids)
	}
	bad := jsonx.Array{jsonx.Object{{Key: "type", Value: jsonx.String("@gcp.GCS")}, {Key: "physical_name", Value: jsonx.String("b")}, {Key: "path", Value: jsonx.String("a\"b")}, {Key: "actions", Value: jsonx.Array{}}}}
	if _, err := desiredGrants(bad); err == nil || !strings.Contains(err.Error(), "characters a GCS access condition cannot hold") {
		t.Fatalf("got %v", err)
	}
	unknown := jsonx.Array{jsonx.Object{{Key: "type", Value: jsonx.String("@gcp.GCS")}, {Key: "physical_name", Value: jsonx.String("b")}, {Key: "path", Value: jsonx.String("")}, {Key: "actions", Value: jsonx.Array{jsonx.String("storage.buckets.delete")}}}}
	if _, err := desiredGrants(unknown); err == nil || err.Error() != "No GCS role covers storage.buckets.delete" {
		t.Fatalf("got %v", err)
	}
}

func TestChangeGrantAddsOnlyItsOwnBindingAndRetriesConflicts(t *testing.T) {
	store := newMemoryStorage("b")
	bucket := store.bucket("b")
	bucket.policy.Bindings = []Binding{{Role: "roles/storage.objectViewer", Members: []string{"user:a@example.com"}}}
	bucket.conflict = 2
	grant := Grant{Bucket: "b", Role: "roles/storage.objectViewer", Path: "docs/"}
	changed, err := changeGrant(context.Background(), store, grant, "serviceAccount:s@p.iam.gserviceaccount.com", true)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if len(bucket.policy.Bindings) != 2 || bucket.policy.Version != 3 {
		t.Fatalf("policy %+v", bucket.policy)
	}
	conditional := bucket.policy.Bindings[1]
	if conditional.Condition == nil || conditional.Condition.Expression != `resource.name.startsWith("projects/_/buckets/b/objects/docs/")` || conditional.Condition.Title != "cloudgear: docs/" {
		t.Fatalf("condition %+v", conditional.Condition)
	}
	if string(bucket.policy.Extra["etag"]) != `"CAE="` {
		t.Fatal("etag dropped")
	}
	again, _ := changeGrant(context.Background(), store, grant, "serviceAccount:s@p.iam.gserviceaccount.com", true)
	if again {
		t.Fatal("second add changed the policy")
	}
	removed, _ := changeGrant(context.Background(), store, grant, "serviceAccount:s@p.iam.gserviceaccount.com", false)
	if !removed || len(bucket.policy.Bindings) != 1 || bucket.policy.Bindings[0].Members[0] != "user:a@example.com" {
		t.Fatalf("policy %+v", bucket.policy)
	}
	bucket.conflict = 3
	if _, err := changeGrant(context.Background(), store, grant, "serviceAccount:x", true); statusOf(err) != 412 {
		t.Fatalf("got %v", err)
	}
	bucket.deleted = true
	if changed, err := changeGrant(context.Background(), store, grant, "serviceAccount:x", false); changed || err != nil {
		t.Fatalf("a removal on a missing bucket should be a no-op: %v %v", changed, err)
	}
}

func TestResolveOutputReferences(t *testing.T) {
	env := fromMap("A", "literal", "B", "@output:@gcp.GCS.site#name")
	if _, err := resolveOutputReferences(env, nil); err != nil {
		t.Fatal(err)
	}
	out, _ := resolveOutputReferences(env, nil)
	if out["B"] != "@output:@gcp.GCS.site#name" {
		t.Fatal("without a context references stay as written")
	}
}
