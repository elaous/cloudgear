package secrets

import (
	"context"
	"errors"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// SecretsManagerAPI is the part of the Secrets Manager client the driver uses.
type SecretsManagerAPI interface {
	GetSecretValue(ctx context.Context, in *secretsmanager.GetSecretValueInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
	ListSecrets(ctx context.Context, in *secretsmanager.ListSecretsInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error)
	PutSecretValue(ctx context.Context, in *secretsmanager.PutSecretValueInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error)
	CreateSecret(ctx context.Context, in *secretsmanager.CreateSecretInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error)
}

type secretsManagerDriver struct {
	client SecretsManagerAPI
	kmsKey string
}

// NewSecretsManagerDriver reads Secrets Manager through the given client.
func NewSecretsManagerDriver(client SecretsManagerAPI, kmsKey string) Driver {
	return &secretsManagerDriver{client: client, kmsKey: kmsKey}
}

func newSecretsManagerDriver(ctx context.Context, options DriverOptions) (Driver, error) {
	var loaders []func(*config.LoadOptions) error
	if options.Region != "" {
		loaders = append(loaders, config.WithRegion(options.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	return NewSecretsManagerDriver(secretsmanager.NewFromConfig(cfg), options.KMSKey), nil
}

func notFound(err error) bool {
	var missing *types.ResourceNotFoundException
	return errors.As(err, &missing)
}

func (d *secretsManagerDriver) Get(ctx context.Context, name string) (string, bool, error) {
	out, err := d.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil {
		if notFound(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if out.SecretString == nil {
		return "", false, nil
	}
	return *out.SecretString, true, nil
}

func (d *secretsManagerDriver) GetMany(ctx context.Context, names []string) (map[string]string, error) {
	found := map[string]string{}
	for _, name := range names {
		value, ok, err := d.Get(ctx, name)
		if err != nil {
			return nil, err
		}
		if ok {
			found[name] = value
		}
	}
	return found, nil
}

func (d *secretsManagerDriver) Names(ctx context.Context, prefix string) ([]string, error) {
	var names []string
	var token *string
	for {
		out, err := d.client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
			Filters:   []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{prefix + "/"}}},
			NextToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, secret := range out.SecretList {
			if name := aws.ToString(secret.Name); isDirectChild(name, prefix) {
				names = append(names, name)
			}
		}
		if out.NextToken == nil {
			break
		}
		token = out.NextToken
	}
	sort.Strings(names)
	return names, nil
}

func (d *secretsManagerDriver) List(ctx context.Context, prefix string) (map[string]string, error) {
	names, err := d.Names(ctx, prefix)
	if err != nil {
		return nil, err
	}
	return d.GetMany(ctx, names)
}

func (d *secretsManagerDriver) Put(ctx context.Context, name, value string) error {
	_, err := d.client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name), SecretString: aws.String(value)})
	if err == nil || !notFound(err) {
		return err
	}
	in := &secretsmanager.CreateSecretInput{Name: aws.String(name), SecretString: aws.String(value)}
	if d.kmsKey != "" {
		in.KmsKeyId = aws.String(d.kmsKey)
	}
	_, err = d.client.CreateSecret(ctx, in)
	return err
}
