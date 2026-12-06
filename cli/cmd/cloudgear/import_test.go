package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type adopter struct {
	recorder
	found map[string]*apply.Adopted
	hints *[]apply.AdoptHint
}

func (a adopter) Adopt(_ context.Context, e plan.DesiredEntry, _ apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	*a.hints = append(*a.hints, hint)
	return a.found[e.PhysicalName], nil
}

type importRig struct {
	dir, config string
	saves       int
	built       int
	hints       []apply.AdoptHint
	st          *state.State
	order       []string
	found       map[string]*apply.Adopted
}

const importConfig = `project: "p"
provider: "aws"
resource { name: "web" type: "@aws.S3" physical_name: "web-bucket" source: "x:1" }
resource { name: "images" type: "@aws.ECR" physical_name: "shop-images" source: "x:2" }
`

func newImportRig(t *testing.T) *importRig {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cloudgear.prototxt")
	if err := os.WriteFile(path, []byte(importConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	return &importRig{dir: dir, config: path, st: state.New("p", "aws"), found: map[string]*apply.Adopted{}}
}

func (r *importRig) run(t *testing.T, opts options, args ...string) error {
	t.Helper()
	cfg, err := readConfig(r.config)
	if err != nil {
		t.Fatal(err)
	}
	opts.config = r.config
	save := func(*state.State) error {
		r.saves++
		if _, err := os.Stat(filepath.Join(r.dir, "policies")); err == nil {
			r.order = append(r.order, "files-before-save")
		}
		return nil
	}
	build := func([]plan.Action) (apply.Drivers, error) {
		r.built++
		var calls []string
		driver := adopter{recorder{&calls}, r.found, &r.hints}
		return apply.Drivers{"@aws.ECR": driver, "@aws.S3": driver}, nil
	}
	return importThings(context.Background(), opts, args, r.config, cfg, r.st, save, build)
}

func wantErr(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("error %v, want %q", err, part)
	}
}

func TestImportRejectsBadFlagCombinations(t *testing.T) {
	r := newImportRig(t)
	wantErr(t, r.run(t, options{}), "Usage: cloudgear import")
	wantErr(t, r.run(t, options{hasArn: true, arn: "nope"}), "is not an ARN")
	wantErr(t, r.run(t, options{all: true}, "web"), "takes no name")
	wantErr(t, r.run(t, options{hasWritePolicies: true, writePolicies: " ", all: true}), "needs a directory")
	wantErr(t, r.run(t, options{}, "@aws.ECR"), "Usage: cloudgear import @aws.ECR <name>")
	wantErr(t, r.run(t, options{}, "images", "id"), "physical id can only be given for a bucket")
	wantErr(t, r.run(t, options{}, "ghost"), `Nothing named "ghost"`)
	if r.saves != 0 || r.built != 0 {
		t.Fatalf("saves=%d built=%d", r.saves, r.built)
	}
}

func TestImportOfAConfigBucketRecordsItWithoutAskingTheCloud(t *testing.T) {
	r := newImportRig(t)
	if err := r.run(t, options{}, "web", "other-bucket"); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.st.Lookup("@aws.S3.web")
	if !ok || !entry.Imported || entry.PhysicalName != "other-bucket" {
		t.Fatalf("%+v", entry)
	}
	if r.built != 0 || r.saves != 1 {
		t.Fatalf("built=%d saves=%d", r.built, r.saves)
	}
}

func TestImportOfABucketByARNRoutesToTheMatchingResource(t *testing.T) {
	r := newImportRig(t)
	if err := r.run(t, options{hasArn: true, arn: "arn:aws:s3:::web-bucket"}); err != nil {
		t.Fatal(err)
	}
	if entry, ok := r.st.Lookup("@aws.S3.web"); !ok || !entry.Imported || entry.PhysicalName != "web-bucket" {
		t.Fatalf("%+v", entry)
	}
	wantErr(t, r.run(t, options{hasArn: true, arn: "arn:aws:s3:::unknown"}), `No bucket named "unknown"`)
	wantErr(t, r.run(t, options{hasArn: true, arn: "arn:aws:s3:::web-bucket/key"}), "names an object")
}

func TestImportNamedResourceUsesTheDriverAndSaves(t *testing.T) {
	r := newImportRig(t)
	r.found["shop-images"] = &apply.Adopted{Outputs: apply.Out("arn", "arn:r")}
	if err := r.run(t, options{}, "@aws.ECR", "images"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.st.Lookup("@aws.ECR.images"); !ok || r.saves != 1 {
		t.Fatalf("saves=%d", r.saves)
	}
	wantErr(t, newImportRig(t).run(t, options{}, "images"), "was not found in the cloud")
}

func TestImportAllAdoptsEverythingFound(t *testing.T) {
	r := newImportRig(t)
	r.found["shop-images"] = &apply.Adopted{Outputs: apply.Out("arn", "arn:r")}
	if err := r.run(t, options{all: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.st.Lookup("@aws.ECR.images"); !ok {
		t.Fatal("ECR not recorded")
	}
	if len(r.hints) == 0 || r.hints[0].ExportPolicies {
		t.Fatalf("%+v", r.hints)
	}
}

func TestImportSavesBeforeWritingPolicyFiles(t *testing.T) {
	r := newImportRig(t)
	policies := filepath.Join(r.dir, "policies")
	r.found["shop-images"] = &apply.Adopted{Outputs: apply.Out("arn", "arn:r"), Files: []apply.AdoptFile{{Path: "images/role.json", Content: "{}"}}}
	opts := options{all: true, hasWritePolicies: true, writePolicies: policies}
	if err := r.run(t, opts); err != nil {
		t.Fatal(err)
	}
	if !r.hints[0].ExportPolicies {
		t.Fatal("hint did not ask for policies")
	}
	if _, err := os.Stat(filepath.Join(policies, "images", "role.json")); err != nil {
		t.Fatal(err)
	}
	if len(r.order) != 0 || r.saves != 1 {
		t.Fatalf("policy files existed before the save: %v", r.order)
	}
}

func TestImportReportsPolicyFilesThatEscapeAfterSaving(t *testing.T) {
	r := newImportRig(t)
	r.found["shop-images"] = &apply.Adopted{Outputs: apply.Out("arn", "arn:r"), Files: []apply.AdoptFile{{Path: "../escape.json", Content: "{}"}}}
	err := r.run(t, options{all: true, hasWritePolicies: true, writePolicies: filepath.Join(r.dir, "policies")})
	wantErr(t, err, "policy files could not be written")
	if _, ok := r.st.Lookup("@aws.ECR.images"); !ok || r.saves != 1 {
		t.Fatalf("import was not saved: saves=%d", r.saves)
	}
}
