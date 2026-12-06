package secrets

import (
	"context"
	"errors"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

type ssmAPI interface {
	GetParameter(ctx context.Context, in *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	GetParametersByPath(ctx context.Context, in *ssm.GetParametersByPathInput, opts ...func(*ssm.Options)) (*ssm.GetParametersByPathOutput, error)
	PutParameter(ctx context.Context, in *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
}

type ssmStore struct {
	client ssmAPI
	kmsKey string
}

func newSSMStore(cfg aws.Config, kmsKey string) Store {
	return ssmStore{client: ssm.NewFromConfig(cfg), kmsKey: kmsKey}
}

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

func (s ssmStore) Names(ctx context.Context, prefix string) ([]string, error) {
	var found []string
	var token *string
	for {
		out, err := s.client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{Path: aws.String(prefix), WithDecryption: aws.Bool(false), NextToken: token})
		if err != nil {
			return nil, err
		}
		for _, parameter := range out.Parameters {
			found = append(found, aws.ToString(parameter.Name))
		}
		if token = out.NextToken; token == nil || *token == "" {
			break
		}
	}
	sort.Strings(found)
	return found, nil
}

func (s ssmStore) Put(ctx context.Context, name, value string) error {
	input := &ssm.PutParameterInput{Name: aws.String(name), Value: aws.String(value), Type: ssmtypes.ParameterTypeSecureString, Overwrite: aws.Bool(true)}
	if s.kmsKey != "" {
		input.KeyId = aws.String(s.kmsKey)
	}
	_, err := s.client.PutParameter(ctx, input)
	return err
}
