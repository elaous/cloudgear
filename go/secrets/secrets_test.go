package secrets

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

func memoryStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	ResetMemory()
	s, err := New("aws")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGetReadsTheEnvironmentThenTheStore(t *testing.T) {
	s := memoryStore(t)
	p, err := s.Path("/app/prod")
	if err != nil {
		t.Fatal(err)
	}
	if err := NewMemoryDriver().Put(context.Background(), "/app/prod/API_KEY", "stored"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Get(context.Background(), "API_KEY"); err != nil || got != "stored" {
		t.Fatalf("%q %v", got, err)
	}
	t.Setenv("API_KEY", "local")
	if got, _ := p.Get(context.Background(), "API_KEY"); got != "local" {
		t.Fatal(got)
	}
	if _, err := p.Get(context.Background(), "MISSING"); err == nil || !strings.Contains(err.Error(), "/app/prod/MISSING was not found") {
		t.Fatal(err)
	}
}

func TestPathsAndNamesAreChecked(t *testing.T) {
	s := memoryStore(t)
	for _, path := range []string{"app", "/", "/a b", "/..", "/a//b", "/" + strings.Repeat("a/", 15) + "a"} {
		if _, err := s.Path(path); err == nil || !strings.Contains(err.Error(), "Invalid secret path") {
			t.Errorf("%q: %v", path, err)
		}
	}
	prefix, all, err := ParsePath("/app/prod/*")
	if err != nil || prefix != "/app/prod" || !all {
		t.Fatal(prefix, all, err)
	}
	if prefix, all, _ = ParsePath("/app/"); prefix != "/app" || all {
		t.Fatal(prefix, all)
	}
	if CheckName("a/b") == nil || CheckName("..") == nil || CheckName("A.b-c_1") != nil {
		t.Fatal("names")
	}
	if CheckEnvName("1A") == nil || CheckEnvName("A_1") != nil {
		t.Fatal("env names")
	}
	if _, err := New("gcp"); err == nil || !strings.Contains(err.Error(), "not supported yet") {
		t.Fatal(err)
	}
}

func TestMemoryListsDirectChildren(t *testing.T) {
	memoryStore(t)
	d := NewMemoryDriver()
	ctx := context.Background()
	for _, name := range []string{"/a/b/X", "/a/b/Y", "/a/b/c/Z", "/a/other"} {
		_ = d.Put(ctx, name, "v")
	}
	names, _ := d.Names(ctx, "/a/b")
	if strings.Join(names, ",") != "/a/b/X,/a/b/Y" {
		t.Fatal(names)
	}
	many, _ := d.GetMany(ctx, []string{"/a/b/X", "/nope"})
	if len(many) != 1 {
		t.Fatal(many)
	}
}

type fakeSSM struct {
	got   []string
	pages int
}

func (f *fakeSSM) GetParameter(_ context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	if *in.Name == "/missing" {
		return nil, &ssmtypes.ParameterNotFound{}
	}
	return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Value: aws.String("v:" + *in.Name)}}, nil
}

func (f *fakeSSM) GetParameters(_ context.Context, in *ssm.GetParametersInput, _ ...func(*ssm.Options)) (*ssm.GetParametersOutput, error) {
	f.got = append(f.got, strings.Join(in.Names, ","))
	out := &ssm.GetParametersOutput{}
	for _, n := range in.Names {
		out.Parameters = append(out.Parameters, ssmtypes.Parameter{Name: aws.String(n), Value: aws.String("v")})
	}
	return out, nil
}

func (f *fakeSSM) GetParametersByPath(_ context.Context, in *ssm.GetParametersByPathInput, _ ...func(*ssm.Options)) (*ssm.GetParametersByPathOutput, error) {
	f.pages++
	if in.NextToken == nil {
		return &ssm.GetParametersByPathOutput{Parameters: []ssmtypes.Parameter{{Name: aws.String("/a/X"), Value: aws.String("1")}}, NextToken: aws.String("t")}, nil
	}
	return &ssm.GetParametersByPathOutput{Parameters: []ssmtypes.Parameter{{Name: aws.String("/a/Y"), Value: aws.String("2")}}}, nil
}

func (f *fakeSSM) PutParameter(_ context.Context, in *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	if in.Type != ssmtypes.ParameterTypeSecureString || !*in.Overwrite || aws.ToString(in.KeyId) != "key" {
		return nil, errors.New("bad put")
	}
	return &ssm.PutParameterOutput{}, nil
}

func TestSSMDriver(t *testing.T) {
	f := &fakeSSM{}
	d := NewSSMDriver(f, "key")
	ctx := context.Background()
	if v, ok, err := d.Get(ctx, "/a/X"); err != nil || !ok || v != "v:/a/X" {
		t.Fatal(v, ok, err)
	}
	if _, ok, err := d.Get(ctx, "/missing"); err != nil || ok {
		t.Fatal(ok, err)
	}
	names := make([]string, 25)
	for i := range names {
		names[i] = "/a/n"
	}
	if _, err := d.GetMany(ctx, names); err != nil || len(f.got) != 3 {
		t.Fatal(f.got, err)
	}
	if list, _ := d.List(ctx, "/a"); len(list) != 2 || f.pages != 2 {
		t.Fatal(list, f.pages)
	}
	if err := d.Put(ctx, "/a/X", "v"); err != nil {
		t.Fatal(err)
	}
}

type fakeManager struct{ created bool }

func (f *fakeManager) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if *in.SecretId == "/missing" {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	return &secretsmanager.GetSecretValueOutput{SecretString: aws.String("v")}, nil
}

func (f *fakeManager) ListSecrets(_ context.Context, in *secretsmanager.ListSecretsInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error) {
	return &secretsmanager.ListSecretsOutput{SecretList: []smtypes.SecretListEntry{{Name: aws.String("/a/B")}, {Name: aws.String("/a/A")}, {Name: aws.String("/a/c/D")}}}, nil
}

func (f *fakeManager) PutSecretValue(_ context.Context, in *secretsmanager.PutSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error) {
	if *in.SecretId == "/new" {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	return &secretsmanager.PutSecretValueOutput{}, nil
}

func (f *fakeManager) CreateSecret(_ context.Context, in *secretsmanager.CreateSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error) {
	f.created = aws.ToString(in.KmsKeyId) == "key"
	return &secretsmanager.CreateSecretOutput{}, nil
}

func TestSecretsManagerDriver(t *testing.T) {
	f := &fakeManager{}
	d := NewSecretsManagerDriver(f, "key")
	ctx := context.Background()
	if _, ok, err := d.Get(ctx, "/missing"); err != nil || ok {
		t.Fatal(ok, err)
	}
	names, _ := d.Names(ctx, "/a")
	if strings.Join(names, ",") != "/a/A,/a/B" {
		t.Fatal(names)
	}
	if list, _ := d.List(ctx, "/a"); len(list) != 2 {
		t.Fatal(list)
	}
	if err := d.Put(ctx, "/new", "v"); err != nil || !f.created {
		t.Fatal(err, f.created)
	}
}

func TestAnInjectedDriverNeedsNoRegisteredService(t *testing.T) {
	if _, err := New("aws", WithService("vault"), WithDriver(NewMemoryDriver())); err != nil {
		t.Fatal(err)
	}
	if _, err := New("aws", WithService("vault")); err == nil {
		t.Fatal("an unknown service without a driver is refused")
	}
}
