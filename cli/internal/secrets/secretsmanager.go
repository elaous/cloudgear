package secrets

import (
	"context"
	"errors"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

type secretsManagerAPI interface {
	GetSecretValue(ctx context.Context, in *secretsmanager.GetSecretValueInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
	ListSecrets(ctx context.Context, in *secretsmanager.ListSecretsInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error)
	PutSecretValue(ctx context.Context, in *secretsmanager.PutSecretValueInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error)
	CreateSecret(ctx context.Context, in *secretsmanager.CreateSecretInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error)
}

type secretsManagerStore struct {
	client secretsManagerAPI
	kmsKey string
}

func newSecretsManagerStore(cfg aws.Config, kmsKey string) Store {
	return secretsManagerStore{client: secretsmanager.NewFromConfig(cfg), kmsKey: kmsKey}
}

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

func (s secretsManagerStore) Names(ctx context.Context, prefix string) ([]string, error) {
	var found []string
	var token *string
	for {
		out, err := s.client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
			Filters:   []smtypes.Filter{{Key: smtypes.FilterNameStringTypeName, Values: []string{prefix + "/"}}},
			NextToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, secret := range out.SecretList {
			if name := aws.ToString(secret.Name); isDirectChild(name, prefix) {
				found = append(found, name)
			}
		}
		if token = out.NextToken; token == nil || *token == "" {
			break
		}
	}
	sort.Strings(found)
	return found, nil
}

func (s secretsManagerStore) Put(ctx context.Context, name, value string) error {
	_, err := s.client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String(name), SecretString: aws.String(value)})
	var missing *smtypes.ResourceNotFoundException
	if err == nil || !errors.As(err, &missing) {
		return err
	}
	input := &secretsmanager.CreateSecretInput{Name: aws.String(name), SecretString: aws.String(value)}
	if s.kmsKey != "" {
		input.KmsKeyId = aws.String(s.kmsKey)
	}
	_, err = s.client.CreateSecret(ctx, input)
	return err
}
