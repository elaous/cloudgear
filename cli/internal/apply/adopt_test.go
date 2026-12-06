package apply

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type fakeAdopter struct {
	Driver
	// found answers by physical name; a missing key is not found.
	found map[string]*Adopted
	fail  map[string]error
	calls *[]AdoptHint
}

func (f fakeAdopter) Adopt(_ context.Context, entry plan.DesiredEntry, _ DriverContext, hint AdoptHint) (*Adopted, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, hint)
	}
	if err := f.fail[entry.PhysicalName]; err != nil {
		return nil, err
	}
	return f.found[entry.PhysicalName], nil
}

func want(typ, name, physical string) plan.DesiredEntry {
	return plan.DesiredEntry{Kind: "resource", Type: typ, Name: name, PhysicalName: physical, Spec: jsonx.Object{}.Set("physical_name", jsonx.String(physical)), Deps: []string{"dep"}}
}

func createAction(d plan.DesiredEntry) plan.Action {
	return plan.Action{Op: plan.Create, Key: state.Key(d.Type, d.Name), Kind: d.Kind, Type: d.Type, Name: d.Name, Desired: &d}
}

func everything(plan.Action) bool { return true }

func TestAdoptEntriesRecordsWhatWasFound(t *testing.T) {
	cert := want("@aws.Certificate", "www.example.com", "www.example.com")
	drivers := Drivers{"@aws.Certificate": fakeAdopter{found: map[string]*Adopted{
		"www.example.com": {Outputs: Out("arn", "arn:aws:acm:us-east-1:1:certificate/x"), Spec: jsonx.Object{}.Set("options", jsonx.Object{}), Notes: []string{"two exist"}, Files: []AdoptFile{{Path: "a.json", Content: "{}"}}},
	}}}
	st := state.New("p", "aws")
	result := AdoptEntries(context.Background(), []plan.Action{createAction(cert)}, st, drivers, everything, AdoptHint{})
	if strings.Join(result.Adopted, ",") != "@aws.Certificate www.example.com" || len(result.Failed)+len(result.Missing)+len(result.Skipped) != 0 {
		t.Fatalf("%+v", result)
	}
	if strings.Join(result.Notes, ",") != "@aws.Certificate www.example.com: two exist" || len(result.Files) != 1 {
		t.Fatalf("%+v", result)
	}
	entry, ok := st.Lookup("@aws.Certificate.www.example.com")
	if !ok || entry.Imported || entry.Kind != "resource" || entry.PhysicalName != "www.example.com" || len(entry.Deps) != 1 || jsonx.Marshal(entry.Outputs) == "{}" || jsonx.MarshalCompact(entry.Spec) != `{"options":{}}` {
		t.Fatalf("%+v", entry)
	}
}

func TestAdoptEntriesRecordsBucketsAsImportedWithoutTheirSpec(t *testing.T) {
	for _, typ := range []string{"@aws.S3", "@gcp.GCS"} {
		bucket := want(typ, "web", "my-web")
		drivers := Drivers{typ: fakeAdopter{found: map[string]*Adopted{"my-web": {Outputs: Out("arn", "x"), Spec: jsonx.Object{}.Set("ignored", jsonx.Bool(true))}}}}
		st := state.New("p", "aws")
		AdoptEntries(context.Background(), []plan.Action{createAction(bucket)}, st, drivers, everything, AdoptHint{})
		entry, _ := st.Lookup(state.Key(typ, "web"))
		if entry == nil || !entry.Imported || jsonx.MarshalCompact(entry.Spec) != `{"physical_name":"my-web"}` {
			t.Fatalf("%s: %+v", typ, entry)
		}
	}
}

func TestAdoptEntriesSortsTheRest(t *testing.T) {
	missing, broken, dry, known, plain := want("@aws.ECR", "missing", "missing"), want("@aws.ECR", "broken", "broken"), want("@aws.ECR", "dry", "dry"), want("@aws.ECR", "known", "known"), want("@aws.EventBus", "plain", "plain")
	dryAction := createAction(dry)
	dryAction.Op = plan.Dry
	st := state.New("p", "aws")
	st.Put(state.Entry{Key: "@aws.ECR.known", Type: "@aws.ECR", Name: "known"})
	drivers := Drivers{"@aws.ECR": fakeAdopter{fail: map[string]error{"broken": errors.New("no access")}}, "@aws.EventBus": &fake{}}
	actions := []plan.Action{createAction(missing), createAction(broken), dryAction, createAction(known), createAction(plain), {Op: plan.Forget, Key: "@aws.ECR.gone", Type: "@aws.ECR", Name: "gone"}}
	result := AdoptEntries(context.Background(), actions, st, drivers, everything, AdoptHint{})
	if strings.Join(result.Missing, ",") != "@aws.ECR missing" || strings.Join(result.Failed, ",") != "@aws.ECR broken: no access" {
		t.Fatalf("%+v", result)
	}
	if strings.Join(result.Skipped, ",") != "@aws.ECR dry,@aws.ECR known,@aws.EventBus plain,@aws.ECR gone" || len(result.Adopted) != 0 {
		t.Fatalf("%+v", result)
	}
}

func TestAdoptEntriesOnlyTakesAnARNForTypesNamedByOne(t *testing.T) {
	ecr := want("@aws.ECR", "repo", "repo")
	var calls []AdoptHint
	drivers := Drivers{"@aws.ECR": fakeAdopter{calls: &calls}}
	result := AdoptEntries(context.Background(), []plan.Action{createAction(ecr)}, state.New("p", "aws"), drivers, everything, AdoptHint{ARN: "arn:aws:ecr:eu-west-1:1:repository/repo"})
	if len(result.Failed) != 1 || result.Failed[0] != "@aws.ECR repo: importing by ARN is not supported for @aws.ECR" || len(calls) != 0 {
		t.Fatalf("%+v %v", result, calls)
	}
}

func TestAdoptEntriesReadsPoliciesOfAnImportedFunctionWithoutRecording(t *testing.T) {
	fn := want("@aws.Lambda", "foo", "app-foo")
	st := state.New("p", "aws")
	st.Put(state.Entry{Key: "@aws.Lambda.foo", Type: "@aws.Lambda", Name: "foo", PhysicalName: "app-foo", Outputs: Out("arn", "kept")})
	var calls []AdoptHint
	drivers := Drivers{"@aws.Lambda": fakeAdopter{calls: &calls, found: map[string]*Adopted{"app-foo": {Outputs: Out("arn", "changed"), Notes: []string{"exported"}, Files: []AdoptFile{{Path: "f/index.json", Content: "{}"}}}}}}
	result := AdoptEntries(context.Background(), []plan.Action{createAction(fn)}, st, drivers, everything, AdoptHint{ExportPolicies: true})
	if strings.Join(result.Skipped, ",") != "@aws.Lambda foo" || strings.Join(result.Notes, ",") != "@aws.Lambda foo: exported" || len(result.Files) != 1 || len(result.Adopted) != 0 {
		t.Fatalf("%+v", result)
	}
	if entry, _ := st.Lookup("@aws.Lambda.foo"); jsonx.MarshalCompact(entry.Outputs) != `{"arn":"kept"}` {
		t.Fatalf("state changed: %+v", entry)
	}
	again := AdoptEntries(context.Background(), []plan.Action{createAction(fn)}, st, drivers, everything, AdoptHint{})
	if len(again.Files) != 0 || len(again.Skipped) != 1 || len(calls) != 1 {
		t.Fatalf("%+v %v", again, calls)
	}
}

func TestAdoptEntriesSelects(t *testing.T) {
	a, b := want("@aws.ECR", "a", "a"), want("@aws.ECR", "b", "b")
	found := map[string]*Adopted{"a": {Outputs: Out("arn", "a")}, "b": {Outputs: Out("arn", "b")}}
	drivers := Drivers{"@aws.ECR": fakeAdopter{found: found}}
	result := AdoptEntries(context.Background(), []plan.Action{createAction(a), createAction(b)}, state.New("p", "aws"), drivers, func(x plan.Action) bool { return x.Name == "b" }, AdoptHint{})
	if strings.Join(result.Adopted, ",") != "@aws.ECR b" || len(result.Skipped) != 0 {
		t.Fatalf("%+v", result)
	}
}

func TestTypeOfARN(t *testing.T) {
	for arn, want := range map[string]string{
		"arn:aws:acm:us-east-1:111122223333:certificate/api": "@aws.Certificate",
		"arn:aws:cloudfront::111122223333:distribution/E1":   "@aws.CloudFront",
		"arn:aws:lambda:eu-west-1:1:function:f":              "@aws.Lambda",
		"arn:aws:events:eu-west-1:1:rule/r":                  "@aws.Schedule",
		"arn:aws:s3:::b":                                     "@aws.S3",
	} {
		if got, err := TypeOfARN(arn); err != nil || got != want {
			t.Fatalf("%s: %q %v", arn, got, err)
		}
	}
	if _, err := TypeOfARN("arn:aws:sqs:us-east-1:1:q"); err == nil || !strings.Contains(err.Error(), "sqs ARN is not supported") {
		t.Fatal(err)
	}
	if _, err := TypeOfARN("nope"); err == nil || !strings.Contains(err.Error(), "is not an ARN") {
		t.Fatal(err)
	}
}

func twoCertificates() ([]plan.Action, map[string]*Adopted) {
	actions := []plan.Action{
		createAction(want("@aws.Certificate", "www.example.com", "www.example.com")),
		createAction(want("@aws.Certificate", "api.example.com", "api.example.com")),
	}
	return actions, nil
}

type byDomain struct {
	Driver
	arnOf map[string]string
}

func (b byDomain) Adopt(_ context.Context, entry plan.DesiredEntry, _ DriverContext, hint AdoptHint) (*Adopted, error) {
	if b.arnOf[entry.PhysicalName] != hint.ARN {
		return nil, errors.New(hint.ARN + " is a certificate for another.example.com, not " + entry.PhysicalName)
	}
	return &Adopted{Outputs: Out("arn", hint.ARN)}, nil
}

func TestAdoptByARNRecordsTheOneEntryThatFits(t *testing.T) {
	actions, _ := twoCertificates()
	arn := "arn:aws:acm:us-east-1:111122223333:certificate/api"
	drivers := Drivers{"@aws.Certificate": byDomain{arnOf: map[string]string{"api.example.com": arn}}}
	st := state.New("p", "aws")
	result := AdoptByARN(context.Background(), actions, st, drivers, "@aws.Certificate", arn, false)
	if strings.Join(result.Adopted, ",") != "@aws.Certificate api.example.com" || len(st.Entries) != 1 || st.Entries[0].Key != "@aws.Certificate.api.example.com" {
		t.Fatalf("%+v %+v", result, st.Entries)
	}
}

func TestAdoptByARNListsEachReasonAndRecordsNothing(t *testing.T) {
	actions, _ := twoCertificates()
	drivers := Drivers{"@aws.Certificate": byDomain{}}
	st := state.New("p", "aws")
	result := AdoptByARN(context.Background(), actions, st, drivers, "@aws.Certificate", "arn:aws:acm:us-east-1:1:certificate/x", false)
	if len(result.Adopted) != 0 || len(st.Entries) != 0 || len(result.Failed) != 2 {
		t.Fatalf("%+v", result)
	}
	for _, line := range result.Failed {
		if !strings.Contains(line, "is a certificate for another.example.com, not ") {
			t.Fatal(line)
		}
	}
}

func TestAdoptByARNJoinsIdenticalReasons(t *testing.T) {
	actions := []plan.Action{createAction(want("@aws.Certificate", "a", "a")), createAction(want("@aws.Certificate", "b", "b"))}
	drivers := Drivers{"@aws.Certificate": fakeAdopter{fail: map[string]error{"a": errors.New("denied"), "b": errors.New("denied")}}}
	result := AdoptByARN(context.Background(), actions, state.New("p", "aws"), drivers, "@aws.Certificate", "arn:aws:acm:us-east-1:1:certificate/x", false)
	if len(result.Failed) != 1 || result.Failed[0] != "denied (a, b)" {
		t.Fatalf("%+v", result.Failed)
	}
}

func TestAdoptByARNNamesEntriesWhenSeveralFit(t *testing.T) {
	actions := []plan.Action{createAction(want("@aws.CloudFront", "a.example.com", "a.example.com")), createAction(want("@aws.CloudFront", "b.example.com", "b.example.com"))}
	found := map[string]*Adopted{"a.example.com": {Outputs: Out("id", "E1")}, "b.example.com": {Outputs: Out("id", "E1")}}
	st := state.New("p", "aws")
	result := AdoptByARN(context.Background(), actions, st, Drivers{"@aws.CloudFront": fakeAdopter{found: found}}, "@aws.CloudFront", "arn:aws:cloudfront::1:distribution/E1", false)
	if len(result.Adopted) != 0 || len(st.Entries) != 0 || len(result.Failed) != 1 || !strings.Contains(result.Failed[0], "fits several entries (a.example.com, b.example.com); say which") {
		t.Fatalf("%+v", result)
	}
}

func TestAdoptByARNMatchesFunctionsByNameBeforeAskingTheCloud(t *testing.T) {
	var calls []AdoptHint
	actions := []plan.Action{createAction(want("@aws.Lambda", "foo", "app-foo")), createAction(want("@aws.Lambda", "bar", "app-bar"))}
	found := map[string]*Adopted{"app-bar": {Outputs: Out("arn", "x")}}
	drivers := Drivers{"@aws.Lambda": fakeAdopter{found: found, calls: &calls}}
	st := state.New("p", "aws")
	result := AdoptByARN(context.Background(), actions, st, drivers, "@aws.Lambda", "arn:aws:lambda:eu-west-1:1:function:app-bar", false)
	if strings.Join(result.Adopted, ",") != "@aws.Lambda bar" || len(calls) != 1 {
		t.Fatalf("%+v %v", result, calls)
	}
	calls = nil
	result = AdoptByARN(context.Background(), actions, state.New("p", "aws"), drivers, "@aws.Lambda", "arn:aws:lambda:eu-west-1:1:function:not-in-config", false)
	if len(calls) != 0 || len(result.Failed) != 1 || result.Failed[0] != `no @aws.Lambda entry is named "not-in-config" in the config` {
		t.Fatalf("%+v %v", result, calls)
	}
}

func TestAdoptByARNExplainsWhenThereIsNothingToTry(t *testing.T) {
	arn := "arn:aws:cloudfront::1:distribution/E1"
	if r := AdoptByARN(context.Background(), nil, state.New("p", "aws"), nil, "@aws.CloudFront", arn, false); len(r.Failed) != 1 || r.Failed[0] != "the config has no @aws.CloudFront entry" {
		t.Fatalf("%+v", r)
	}
	action := createAction(want("@aws.CloudFront", "a.example.com", "a.example.com"))
	st := state.New("p", "aws")
	st.Put(state.Entry{Key: action.Key})
	if r := AdoptByARN(context.Background(), []plan.Action{action}, st, nil, "@aws.CloudFront", arn, false); len(r.Failed) != 1 || r.Failed[0] != "all 1 @aws.CloudFront entries in the config are already imported or are not managed here" {
		t.Fatalf("%+v", r)
	}
}

func TestAdoptByARNLimitsTheReasonsListed(t *testing.T) {
	var actions []plan.Action
	fail := map[string]error{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		actions = append(actions, createAction(want("@aws.Certificate", name, name)))
		fail[name] = errors.New("reason " + name)
	}
	result := AdoptByARN(context.Background(), actions, state.New("p", "aws"), Drivers{"@aws.Certificate": fakeAdopter{fail: fail}}, "@aws.Certificate", "arn:aws:acm:us-east-1:1:certificate/x", false)
	if len(result.Failed) != 6 || result.Failed[5] != "... and 2 more" {
		t.Fatalf("%v", result.Failed)
	}
}
