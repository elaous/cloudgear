package secrets

import (
	"context"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

type fakeSSM struct {
	calls []any
}

func (f *fakeSSM) GetParameter(_ context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	f.calls = append(f.calls, in)
	if *in.Name == "/x/missing" {
		return nil, &ssmtypes.ParameterNotFound{}
	}
	return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Name: in.Name, Value: aws.String("v")}}, nil
}

func (f *fakeSSM) GetParametersByPath(_ context.Context, in *ssm.GetParametersByPathInput, _ ...func(*ssm.Options)) (*ssm.GetParametersByPathOutput, error) {
	f.calls = append(f.calls, in)
	if in.NextToken != nil {
		return &ssm.GetParametersByPathOutput{Parameters: []ssmtypes.Parameter{{Name: aws.String("/x/a")}}}, nil
	}
	return &ssm.GetParametersByPathOutput{Parameters: []ssmtypes.Parameter{{Name: aws.String("/x/b")}}, NextToken: aws.String("t")}, nil
}

func (f *fakeSSM) PutParameter(_ context.Context, in *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	f.calls = append(f.calls, in)
	return &ssm.PutParameterOutput{}, nil
}

func TestSSMReadsWithDecryptionListsByPathAndWritesSecureStrings(t *testing.T) {
	fake := &fakeSSM{}
	store := ssmStore{client: fake, kmsKey: "key-id"}
	ctx := context.Background()
	if v, ok, err := store.Get(ctx, "/x/a"); err != nil || !ok || v != "v" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
	if _, ok, err := store.Get(ctx, "/x/missing"); err != nil || ok {
		t.Fatalf("%v %v", ok, err)
	}
	if in := fake.calls[0].(*ssm.GetParameterInput); !*in.WithDecryption || *in.Name != "/x/a" {
		t.Fatalf("%+v", in)
	}
	fake.calls = nil
	names, err := store.Names(ctx, "/x")
	if err != nil || !reflect.DeepEqual(names, []string{"/x/a", "/x/b"}) {
		t.Fatalf("%v %v", names, err)
	}
	for _, call := range fake.calls {
		if in := call.(*ssm.GetParametersByPathInput); *in.WithDecryption || *in.Path != "/x" {
			t.Fatalf("%+v", in)
		}
	}
	fake.calls = nil
	if err := store.Put(ctx, "/x/new", "secret-value"); err != nil {
		t.Fatal(err)
	}
	in := fake.calls[0].(*ssm.PutParameterInput)
	if *in.Name != "/x/new" || *in.Value != "secret-value" || in.Type != ssmtypes.ParameterTypeSecureString || !*in.Overwrite || *in.KeyId != "key-id" {
		t.Fatalf("%+v", in)
	}
	fake.calls = nil
	if err := (ssmStore{client: fake}).Put(ctx, "/x/new", "v"); err != nil || fake.calls[0].(*ssm.PutParameterInput).KeyId != nil {
		t.Fatal("no key id expected")
	}
}

type fakeSM struct {
	existing map[string]bool
	calls    []string
	created  *secretsmanager.CreateSecretInput
}

func (f *fakeSM) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if !f.existing[*in.SecretId] {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	return &secretsmanager.GetSecretValueOutput{SecretString: aws.String("v-" + *in.SecretId)}, nil
}

func (f *fakeSM) ListSecrets(_ context.Context, in *secretsmanager.ListSecretsInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error) {
	f.calls = append(f.calls, "list:"+in.Filters[0].Values[0])
	if in.NextToken == nil {
		return &secretsmanager.ListSecretsOutput{SecretList: []smtypes.SecretListEntry{{Name: aws.String("/x/b")}, {Name: aws.String("/x/deeper/c")}}, NextToken: aws.String("t")}, nil
	}
	return &secretsmanager.ListSecretsOutput{SecretList: []smtypes.SecretListEntry{{Name: aws.String("/x/a")}, {Name: aws.String("/xx/d")}}}, nil
}

func (f *fakeSM) PutSecretValue(_ context.Context, in *secretsmanager.PutSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error) {
	f.calls = append(f.calls, "put:"+*in.SecretId)
	if !f.existing[*in.SecretId] {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	return &secretsmanager.PutSecretValueOutput{}, nil
}

func (f *fakeSM) CreateSecret(_ context.Context, in *secretsmanager.CreateSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error) {
	f.calls = append(f.calls, "create:"+*in.Name)
	f.created = in
	return &secretsmanager.CreateSecretOutput{}, nil
}

func TestSecretsManagerReadsListsAndCreatesWhatItCannotUpdate(t *testing.T) {
	fake := &fakeSM{existing: map[string]bool{"/x/a": true}}
	store := secretsManagerStore{client: fake, kmsKey: "kms-1"}
	ctx := context.Background()
	if v, ok, err := store.Get(ctx, "/x/a"); err != nil || !ok || v != "v-/x/a" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
	if _, ok, err := store.Get(ctx, "/x/none"); err != nil || ok {
		t.Fatalf("%v %v", ok, err)
	}
	names, err := store.Names(ctx, "/x")
	if err != nil || !reflect.DeepEqual(names, []string{"/x/a", "/x/b"}) {
		t.Fatalf("%v %v", names, err)
	}
	if !reflect.DeepEqual(fake.calls, []string{"list:/x/", "list:/x/"}) {
		t.Fatalf("%v", fake.calls)
	}
	fake.calls = nil
	if err := store.Put(ctx, "/x/a", "again"); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "/x/fresh", "new"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"put:/x/a", "put:/x/fresh", "create:/x/fresh"}; !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("%v", fake.calls)
	}
	if *fake.created.SecretString != "new" || *fake.created.KmsKeyId != "kms-1" {
		t.Fatalf("%+v", fake.created)
	}
}
