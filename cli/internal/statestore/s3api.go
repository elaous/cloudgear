package statestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// SDKOptions adjusts the SDK client; tests point it at a local server.
type SDKOptions struct {
	Endpoint string
	Config   func(*aws.Config)
}

// SDK is the API backed by the AWS SDK for Go v2.
type SDK struct {
	location S3Location
	options  SDKOptions
	cfg      aws.Config

	mu     sync.Mutex
	client *s3.Client
}

func NewSDK(ctx context.Context, location S3Location, options SDKOptions) (*SDK, error) {
	loadOptions := []func(*config.LoadOptions) error{}
	if location.Region != "" {
		loadOptions = append(loadOptions, config.WithRegion(location.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return nil, err
	}
	if options.Config != nil {
		options.Config(&cfg)
	}
	sdk := &SDK{location: location, options: options, cfg: cfg}
	sdk.client = sdk.newClient(cfg.Region)
	return sdk, nil
}

func (s *SDK) newClient(region string) *s3.Client {
	return s3.NewFromConfig(s.cfg, func(o *s3.Options) {
		if region != "" {
			o.Region = region
		}
		if s.options.Endpoint != "" {
			o.BaseEndpoint = aws.String(s.options.Endpoint)
			o.UsePathStyle = true
		}
	})
}

// do runs call and, when the bucket answers from another region, once more against that region.
func (s *SDK) do(call func(*s3.Client) error) error {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	err := call(client)
	var re *smithyhttp.ResponseError
	if err != nil && errors.As(err, &re) && (re.HTTPStatusCode() == http.StatusMovedPermanently || re.HTTPStatusCode() == http.StatusBadRequest) {
		if region := re.HTTPResponse().Header.Get("X-Amz-Bucket-Region"); region != "" {
			s.mu.Lock()
			s.client = s.newClient(region)
			client = s.client
			s.mu.Unlock()
			err = call(client)
		}
	}
	return classify(err)
}

// classify maps SDK errors onto the package's sentinel errors, keeping the SDK error as the cause.
func classify(err error) error {
	if err == nil {
		return nil
	}
	status := 0
	var re *smithyhttp.ResponseError
	if errors.As(err, &re) {
		status = re.HTTPStatusCode()
	}
	code := ""
	var api smithy.APIError
	if errors.As(err, &api) {
		code = api.ErrorCode()
	}
	wrap := func(sentinel error) error { return &classified{sentinel: sentinel, cause: err} }
	switch {
	case code == "PreconditionFailed" || status == http.StatusPreconditionFailed:
		return wrap(ErrPreconditionFailed)
	case code == "ConditionalRequestConflict" || status == http.StatusConflict:
		return wrap(ErrConflict)
	case code == "NoSuchBucket":
		return wrap(ErrNoSuchBucket)
	case code == "NoSuchKey" || code == "NotFound" || status == http.StatusNotFound:
		return wrap(ErrNotFound)
	case code == "AccessDenied" || status == http.StatusForbidden:
		return wrap(ErrAccessDenied)
	}
	return err
}

func (s *SDK) Get(ctx context.Context, key string) (*Object, error) {
	var out *Object
	err := s.do(func(c *s3.Client) error {
		res, err := c.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.location.Bucket), Key: aws.String(key)})
		if err != nil {
			return err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		if res.ETag == nil {
			return fmt.Errorf("The bucket returned no ETag for %s", key)
		}
		out = &Object{Text: string(body), ETag: *res.ETag}
		return nil
	})
	return out, err
}

func (s *SDK) Put(ctx context.Context, key, text string, cond Condition) (string, error) {
	var etag string
	err := s.do(func(c *s3.Client) error {
		input := &s3.PutObjectInput{
			Bucket:      aws.String(s.location.Bucket),
			Key:         aws.String(key),
			Body:        bytes.NewReader([]byte(text)),
			ContentType: aws.String("application/json"),
		}
		if cond.IfMatch != "" {
			input.IfMatch = aws.String(cond.IfMatch)
		}
		if cond.IfNoneMatch != "" {
			input.IfNoneMatch = aws.String(cond.IfNoneMatch)
		}
		res, err := c.PutObject(ctx, input)
		if err != nil {
			return err
		}
		if res.ETag != nil {
			etag = *res.ETag
		}
		return nil
	})
	return etag, err
}

func (s *SDK) Delete(ctx context.Context, key string, cond Condition) error {
	return s.do(func(c *s3.Client) error {
		input := &s3.DeleteObjectInput{Bucket: aws.String(s.location.Bucket), Key: aws.String(key)}
		if cond.IfMatch != "" {
			input.IfMatch = aws.String(cond.IfMatch)
		}
		_, err := c.DeleteObject(ctx, input)
		return err
	})
}

// classified reads as the SDK error and matches a sentinel.
type classified struct {
	sentinel error
	cause    error
}

func (c *classified) Error() string        { return c.cause.Error() }
func (c *classified) Unwrap() error        { return c.cause }
func (c *classified) Is(target error) bool { return target == c.sentinel }
