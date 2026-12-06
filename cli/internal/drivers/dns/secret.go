package dns

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/elaous/cloudgear/cli/internal/config"
)

type SecretStore interface {
	Get(ctx context.Context, name string) (value string, ok bool, err error)
}

var StoreFor = func(ctx context.Context, service, region string) (SecretStore, error) {
	var loaders []func(*awsconfig.LoadOptions) error
	if region != "" {
		loaders = append(loaders, awsconfig.WithRegion(region))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	switch service {
	case "ssm":
		return ssmStore{ssm.NewFromConfig(cfg)}, nil
	case "secretsmanager":
		return secretsManagerStore{secretsmanager.NewFromConfig(cfg)}, nil
	}
	return nil, fmt.Errorf("Unknown secret service %q", service)
}

var (
	secretsMu    sync.Mutex
	secretValues = map[string]string{}
)

func SetMemorySecret(name, value string) {
	secretsMu.Lock()
	defer secretsMu.Unlock()
	secretValues[name] = value
}

type memoryStore struct{}

func (memoryStore) Get(_ context.Context, name string) (string, bool, error) {
	secretsMu.Lock()
	defer secretsMu.Unlock()
	value, ok := secretValues[name]
	return value, ok, nil
}

func ReadSecretRef(ctx context.Context, ref config.SecretRef, region string) (string, error) {
	if local, ok := os.LookupEnv(ref.Name); ok {
		return local, nil
	}
	if ref.Region != "" {
		region = ref.Region
	}
	var store SecretStore = memoryStore{}
	if os.Getenv("CLOUDGEAR_SECRETS_DRIVER") != "memory" {
		var err error
		if store, err = StoreFor(ctx, ref.Service, region); err != nil {
			return "", err
		}
	}
	value, ok, err := store.Get(ctx, ref.Path+"/"+ref.Name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("Secret %s/%s was not found; set it with `cloudgear secrets set`", ref.Path, ref.Name)
	}
	return value, nil
}

type ssmStore struct{ client *ssm.Client }

func (s ssmStore) Get(ctx context.Context, name string) (string, bool, error) {
	out, err := s.client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name), WithDecryption: aws.Bool(true)})
	if err != nil {
		var missing *ssmtypes.ParameterNotFound
		if errors.As(err, &missing) {
			return "", false, nil
		}
		return "", false, err
	}
	if out.Parameter == nil || out.Parameter.Value == nil {
		return "", false, nil
	}
	return *out.Parameter.Value, true, nil
}

type secretsManagerStore struct{ client *secretsmanager.Client }

func (s secretsManagerStore) Get(ctx context.Context, name string) (string, bool, error) {
	out, err := s.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		var missing *smtypes.ResourceNotFoundException
		if errors.As(err, &missing) {
			return "", false, nil
		}
		return "", false, err
	}
	if out.SecretString == nil {
		return "", false, nil
	}
	return *out.SecretString, true, nil
}
