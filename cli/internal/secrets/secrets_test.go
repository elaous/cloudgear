package secrets

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
)

func useMemory(t *testing.T) {
	t.Helper()
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	ResetMemory()
}

func ref(path, name string) config.SecretRef {
	return config.SecretRef{Provider: "aws", Service: "ssm", Path: path, Name: name}
}

func binding(path, name, env string) config.SecretBinding {
	return config.SecretBinding{SecretRef: ref(path, name), Env: env}
}

func basic() *config.Config {
	return &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{
		binding("/cloudgear/myproject", "STRIPE_KEY", "STRIPE_KEY"),
		binding("/cloudgear/myproject", "DB_URL", "DB_URL"),
	}}}}
}

func put(t *testing.T, name, value string) {
	t.Helper()
	if err := (Memory{}).Put(context.Background(), name, value); err != nil {
		t.Fatal(err)
	}
}

func keysOf(values map[string]string) []string {
	var keys []string
	for k := range values {
		keys = append(keys, k)
	}
	return keys
}

func set(t *testing.T, cfg *config.Config, values map[string]string, options SetOptions) (SetResult, error) {
	t.Helper()
	return Set(context.Background(), cfg, values, keysOf(values), options)
}

func TestGroupsCollectFunctionsAndDNSTokensPerPath(t *testing.T) {
	token := ref("/cloudgear/myproject", "GANDI_TOKEN")
	cfg := &config.Config{Certificate: []config.Certificate{{DNS: config.DNS{Token: &token}}}}
	groups := Groups(cfg)
	if len(groups) != 1 || !reflect.DeepEqual(groups[0].Names, []string{"GANDI_TOKEN"}) {
		t.Fatalf("%+v", groups)
	}
}

func TestGroupsSplitByServiceAndSortByKey(t *testing.T) {
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{
		{SecretRef: config.SecretRef{Service: "ssm", Path: "/b", Name: "X"}, Env: "X"},
		{SecretRef: config.SecretRef{Service: "secretsmanager", Path: "/b", Name: "Y"}, Env: "Y"},
		{SecretRef: config.SecretRef{Service: "ssm", Path: "/a", Name: "Z"}, Env: "RENAMED"},
		{SecretRef: config.SecretRef{Service: "ssm", Path: "/a"}, All: true},
	}}}}
	var keys []string
	for _, g := range Groups(cfg) {
		keys = append(keys, g.Key)
	}
	if want := []string{"secretsmanager|||/b", "ssm|||/a", "ssm|||/b"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("%v", keys)
	}
	a := Groups(cfg)[1]
	if !a.All || a.Aliases["Z"] != "RENAMED" {
		t.Fatalf("%+v", a)
	}
}

func TestSetStoresDeclaredNamesAndReportsMissingAndUndeclared(t *testing.T) {
	useMemory(t)
	result, err := set(t, basic(), map[string]string{"STRIPE_KEY": "sk", "OTHER": "x"}, SetOptions{Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Written{{Path: "/cloudgear/myproject", Names: []string{"STRIPE_KEY"}}}; !reflect.DeepEqual(result.Written, want) {
		t.Fatalf("%+v", result.Written)
	}
	if !reflect.DeepEqual(result.Missing, []string{"/cloudgear/myproject/DB_URL"}) || !reflect.DeepEqual(result.Undeclared, []string{"OTHER"}) {
		t.Fatalf("%+v", result)
	}
	if v, ok, _ := (Memory{}).Get(context.Background(), "/cloudgear/myproject/STRIPE_KEY"); !ok || v != "sk" {
		t.Fatal("not stored")
	}
	if _, ok, _ := (Memory{}).Get(context.Background(), "/cloudgear/myproject/OTHER"); ok {
		t.Fatal("undeclared name stored")
	}
}

func TestSetAllStoresUndeclaredNamesUnderTheOnlyPath(t *testing.T) {
	useMemory(t)
	if _, err := set(t, basic(), map[string]string{"EXTRA": "e"}, SetOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := (Memory{}).Get(context.Background(), "/cloudgear/myproject/EXTRA"); v != "e" {
		t.Fatalf("%q", v)
	}
}

func TestSetAllNeedsAPathWhenSeveralAreDeclared(t *testing.T) {
	useMemory(t)
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{binding("/a", "A", "A"), binding("/b", "B", "B")}}}}
	_, err := set(t, cfg, map[string]string{"EXTRA": "e"}, SetOptions{All: true})
	if err == nil || err.Error() != "--all needs --path when the app declares more than one path" {
		t.Fatalf("%v", err)
	}
	if _, err := set(t, cfg, map[string]string{"EXTRA": "e"}, SetOptions{All: true, Path: "/b"}); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := (Memory{}).Get(context.Background(), "/b/EXTRA"); v != "e" {
		t.Fatalf("%q", v)
	}
}

func TestSetPathMustBeDeclared(t *testing.T) {
	useMemory(t)
	_, err := set(t, basic(), map[string]string{}, SetOptions{Path: "/nowhere"})
	if err == nil || err.Error() != "No secrets are declared under /nowhere" {
		t.Fatalf("%v", err)
	}
}

func TestSetOneNameNothingReadsIsAnError(t *testing.T) {
	useMemory(t)
	_, err := set(t, basic(), map[string]string{"NOPE": "x"}, SetOptions{Only: "NOPE"})
	if err == nil || err.Error() != "No function or DNS declaration reads NOPE" {
		t.Fatalf("%v", err)
	}
}

func TestSetOneNameLimitsMissingToIt(t *testing.T) {
	useMemory(t)
	result, err := set(t, basic(), map[string]string{"STRIPE_KEY": "sk"}, SetOptions{Only: "STRIPE_KEY"})
	if err != nil || len(result.Missing) != 0 || len(result.Written) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	result, _ = set(t, basic(), map[string]string{}, SetOptions{Only: "DB_URL"})
	if !reflect.DeepEqual(result.Missing, []string{"/cloudgear/myproject/DB_URL"}) {
		t.Fatalf("%+v", result)
	}
}

func TestSetSkipsEmptyValues(t *testing.T) {
	useMemory(t)
	result, err := set(t, basic(), map[string]string{"STRIPE_KEY": "", "DB_URL": "u"}, SetOptions{})
	if err != nil || !reflect.DeepEqual(result.Empty, []string{"STRIPE_KEY"}) || !reflect.DeepEqual(result.Written[0].Names, []string{"DB_URL"}) {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestSetReadsARenamedBindingFromItsVariableName(t *testing.T) {
	useMemory(t)
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{{SecretRef: config.SecretRef{Service: "secretsmanager", Path: "/cloudgear/myproject", Name: "stripe-key"}, Env: "API_KEY"}}}}}
	result, err := set(t, cfg, map[string]string{"API_KEY": "k"}, SetOptions{})
	if err != nil || len(result.Undeclared) != 0 {
		t.Fatalf("%+v %v", result, err)
	}
	if want := []Written{{Path: "/cloudgear/myproject", Names: []string{"stripe-key"}}}; !reflect.DeepEqual(result.Written, want) {
		t.Fatalf("%+v", result.Written)
	}
	if v, _, _ := (Memory{}).Get(context.Background(), "/cloudgear/myproject/stripe-key"); v != "k" {
		t.Fatalf("%q", v)
	}
}

func TestSetLimitsValuesByBytes(t *testing.T) {
	useMemory(t)
	_, err := set(t, basic(), map[string]string{"STRIPE_KEY": strings.Repeat("é", 2100)}, SetOptions{})
	if err == nil || !strings.Contains(err.Error(), "STRIPE_KEY is longer than the 4096 bytes ssm stores") {
		t.Fatalf("%v", err)
	}
}

func TestSetKeepsTheOrderOfUndeclaredNames(t *testing.T) {
	useMemory(t)
	values := map[string]string{"Z": "1", "A": "2", "M": "3", "STRIPE_KEY": "s"}
	result, err := Set(context.Background(), basic(), values, []string{"Z", "A", "STRIPE_KEY", "M"}, SetOptions{})
	if err != nil || !reflect.DeepEqual(result.Undeclared, []string{"Z", "A", "M"}) {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestStatusListsPresentMissingAndUnused(t *testing.T) {
	useMemory(t)
	put(t, "/cloudgear/myproject/STRIPE_KEY", "v")
	put(t, "/cloudgear/myproject/STALE", "v")
	put(t, "/cloudgear/myproject/deeper/NESTED", "v")
	statuses, err := Status(context.Background(), basic(), "")
	if err != nil || len(statuses) != 1 {
		t.Fatalf("%+v %v", statuses, err)
	}
	s := statuses[0]
	if !reflect.DeepEqual(s.Present, []string{"STRIPE_KEY"}) || !reflect.DeepEqual(s.Missing, []string{"DB_URL"}) || !reflect.DeepEqual(s.Unused, []string{"STALE"}) {
		t.Fatalf("%+v", s)
	}
}

func TestStatusOfAWildcardPathListsWhatIsStored(t *testing.T) {
	useMemory(t)
	put(t, "/cloudgear/myproject/ANY", "v")
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{{SecretRef: ref("/cloudgear/myproject", ""), All: true}}}}}
	statuses, err := Status(context.Background(), cfg, "")
	if err != nil || !reflect.DeepEqual(statuses[0].Present, []string{"ANY"}) || len(statuses[0].Unused) != 0 {
		t.Fatalf("%+v %v", statuses, err)
	}
}

type recordingStore struct {
	Memory
	service, region, kms string
	namesErr             error
}

func (r recordingStore) Names(ctx context.Context, prefix string) ([]string, error) {
	if r.namesErr != nil {
		return nil, r.namesErr
	}
	return r.Memory.Names(ctx, prefix)
}

func TestTheGroupsRegionWinsOverTheDefault(t *testing.T) {
	ResetMemory()
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	var seen []string
	previous := Connect
	t.Cleanup(func() { Connect = previous })
	Connect = func(_ context.Context, service, region, kms string) (Store, error) {
		seen = append(seen, service+"/"+region+"/"+kms)
		return recordingStore{}, nil
	}
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{
		{SecretRef: config.SecretRef{Service: "ssm", Region: "eu-west-1", Path: "/a", Name: "A"}, Env: "A"},
		{SecretRef: config.SecretRef{Service: "secretsmanager", KMSKey: "k", Path: "/b", Name: "B"}, Env: "B"},
	}}}}
	if _, err := Status(context.Background(), cfg, "us-east-2"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"secretsmanager/us-east-2/k", "ssm/eu-west-1/"}; !reflect.DeepEqual(seen, want) {
		t.Fatalf("%v", seen)
	}
}

func TestRegionPrecedence(t *testing.T) {
	t.Setenv("AWS_REGION", "env-1")
	t.Setenv("AWS_DEFAULT_REGION", "env-2")
	if got := Region(&config.Config{Region: "cfg"}, "flag"); got != "cfg" {
		t.Fatal(got)
	}
	if got := Region(&config.Config{}, "flag"); got != "flag" {
		t.Fatal(got)
	}
	if got := Region(&config.Config{}, ""); got != "env-1" {
		t.Fatal(got)
	}
	t.Setenv("AWS_REGION", "")
	if got := Region(&config.Config{}, ""); got != "env-2" {
		t.Fatal(got)
	}
}

func TestCheckEnvironmentPassesWithoutSecrets(t *testing.T) {
	if err := CheckEnvironment(context.Background(), &config.Config{}, ""); err != nil {
		t.Fatal(err)
	}
}

func TestCheckEnvironmentNamesTheMissingSecrets(t *testing.T) {
	useMemory(t)
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{binding("/app", "STRIPE_KEY", "STRIPE_KEY")}}}}
	err := CheckEnvironment(context.Background(), cfg, "eu-west-1")
	want := "Secrets the functions need are not stored: /app/STRIPE_KEY\nStore them with `cloudgear secrets set`. Pass --skip-env-check to deploy anyway."
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}
	put(t, "/app/STRIPE_KEY", "sk")
	if err := CheckEnvironment(context.Background(), cfg, "eu-west-1"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckEnvironmentAcceptsADNSTokenFromTheEnvironment(t *testing.T) {
	useMemory(t)
	token := ref("/app", "GANDI_TOKEN")
	cfg := &config.Config{Certificate: []config.Certificate{{DNS: config.DNS{Token: &token}}}}
	if err := CheckEnvironment(context.Background(), cfg, ""); err == nil || !strings.Contains(err.Error(), "/app/GANDI_TOKEN") {
		t.Fatalf("%v", err)
	}
	t.Setenv("GANDI_TOKEN", "from-env")
	if err := CheckEnvironment(context.Background(), cfg, ""); err != nil {
		t.Fatal(err)
	}
}

func TestCheckEnvironmentExplainsAListFailure(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	previous := Connect
	t.Cleanup(func() { Connect = previous })
	Connect = func(context.Context, string, string, string) (Store, error) {
		return recordingStore{namesErr: os.ErrPermission}, nil
	}
	cfg := &config.Config{Function: []config.Function{{Secret: []config.SecretBinding{binding("/app", "A", "A")}}}}
	err := CheckEnvironment(context.Background(), cfg, "")
	want := "Could not check that the secrets are stored (permission denied); the deploying identity needs list access to the secret store.\nPass --skip-env-check to deploy anyway."
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}
}

func TestOpenRefusesAnUnknownService(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "x")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "x")
	_, err := Open(context.Background(), "nope", "us-east-1", "")
	if err == nil || err.Error() != `No secret driver for "aws/nope"` {
		t.Fatalf("%v", err)
	}
}

func TestMemoryListsOnlyDirectChildren(t *testing.T) {
	ResetMemory()
	for name, value := range map[string]string{"/a/one": "1", "/a/two": "2", "/a/deeper/three": "3", "/b/four": "4", "/ab/five": "5"} {
		put(t, name, value)
	}
	names, _ := Memory{}.Names(context.Background(), "/a")
	if !reflect.DeepEqual(names, []string{"/a/one", "/a/two"}) {
		t.Fatalf("%v", names)
	}
	if _, ok, _ := (Memory{}).Get(context.Background(), "/nope"); ok {
		t.Fatal("found")
	}
}

func TestEnvFileGuard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	run("init", "-q")
	write(".gitignore", ".env*\n")
	ignored := write(".env.prod", "A=1\n")
	if err := CheckEnvFileIgnored(ignored, false); err != nil {
		t.Fatalf("ignored file refused: %v", err)
	}
	plain := write("prod.env", "A=1\n")
	err := CheckEnvFileIgnored(plain, false)
	if err == nil || !strings.Contains(err.Error(), plain+" is not ignored by git; add it to .gitignore (for example `.env*`), or pass --allow-unignored") {
		t.Fatalf("%v", err)
	}
	if err := CheckEnvFileIgnored(plain, true); err != nil {
		t.Fatalf("allowed file refused: %v", err)
	}
	dashed := write("-n.env", "A=1\n")
	err = CheckEnvFileIgnored(dashed, false)
	if err == nil || !strings.Contains(err.Error(), "is not ignored by git") {
		t.Fatalf("a dash-leading name must be read as a path: %v", err)
	}
	run("add", "-f", "prod.env")
	err = CheckEnvFileIgnored(plain, true)
	if err == nil || !strings.Contains(err.Error(), "is tracked by git; remove it from the repository (git rm --cached) before loading secrets from it") {
		t.Fatalf("%v", err)
	}
}

func TestEnvFileGuardFailsClosedWhenGitCannotRun(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "prod.env")
	if err := os.WriteFile(file, []byte("A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckEnvFileIgnored(file, true); err == nil || !strings.Contains(err.Error(), "could not ask git") {
		t.Fatalf("%v", err)
	}
}
