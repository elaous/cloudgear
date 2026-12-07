package secrets

import (
	"context"
	"errors"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// ssmBatch is the most names GetParameters takes.
const ssmBatch = 10

// SSMAPI is the part of the SSM client the driver uses.
type SSMAPI interface {
	GetParameter(ctx context.Context, in *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	GetParameters(ctx context.Context, in *ssm.GetParametersInput, opts ...func(*ssm.Options)) (*ssm.GetParametersOutput, error)
	GetParametersByPath(ctx context.Context, in *ssm.GetParametersByPathInput, opts ...func(*ssm.Options)) (*ssm.GetParametersByPathOutput, error)
	PutParameter(ctx context.Context, in *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
}

type ssmDriver struct {
	client SSMAPI
	kmsKey string
}

// NewSSMDriver reads Parameter Store through the given client.
func NewSSMDriver(client SSMAPI, kmsKey string) Driver {
	return &ssmDriver{client: client, kmsKey: kmsKey}
}

func newSSMDriver(ctx context.Context, options DriverOptions) (Driver, error) {
	var loaders []func(*config.LoadOptions) error
	if options.Region != "" {
		loaders = append(loaders, config.WithRegion(options.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	return NewSSMDriver(ssm.NewFromConfig(cfg), options.KMSKey), nil
}

func (d *ssmDriver) Get(ctx context.Context, name string) (string, bool, error) {
	out, err := d.client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name), WithDecryption: aws.Bool(true)})
	if err != nil {
		var missing *types.ParameterNotFound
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

func (d *ssmDriver) GetMany(ctx context.Context, names []string) (map[string]string, error) {
	found := map[string]string{}
	for i := 0; i < len(names); i += ssmBatch {
		end := min(i+ssmBatch, len(names))
		out, err := d.client.GetParameters(ctx, &ssm.GetParametersInput{Names: names[i:end], WithDecryption: aws.Bool(true)})
		if err != nil {
			return nil, err
		}
		for _, p := range out.Parameters {
			found[aws.ToString(p.Name)] = aws.ToString(p.Value)
		}
	}
	return found, nil
}

func (d *ssmDriver) byPath(ctx context.Context, prefix string, decrypt bool) (map[string]string, error) {
	found := map[string]string{}
	var token *string
	for {
		out, err := d.client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{Path: aws.String(prefix), WithDecryption: aws.Bool(decrypt), NextToken: token})
		if err != nil {
			return nil, err
		}
		for _, p := range out.Parameters {
			found[aws.ToString(p.Name)] = aws.ToString(p.Value)
		}
		if out.NextToken == nil {
			return found, nil
		}
		token = out.NextToken
	}
}

func (d *ssmDriver) List(ctx context.Context, prefix string) (map[string]string, error) {
	return d.byPath(ctx, prefix, true)
}

func (d *ssmDriver) Names(ctx context.Context, prefix string) ([]string, error) {
	found, err := d.byPath(ctx, prefix, false)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func (d *ssmDriver) Put(ctx context.Context, name, value string) error {
	in := &ssm.PutParameterInput{Name: aws.String(name), Value: aws.String(value), Type: types.ParameterTypeSecureString, Overwrite: aws.Bool(true)}
	if d.kmsKey != "" {
		in.KeyId = aws.String(d.kmsKey)
	}
	_, err := d.client.PutParameter(ctx, in)
	return err
}
