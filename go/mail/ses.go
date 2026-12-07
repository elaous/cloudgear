package mail

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// SESAPI is the part of the SES v2 client the driver uses.
type SESAPI interface {
	SendEmail(ctx context.Context, in *sesv2.SendEmailInput, opts ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

type sesDriver struct{ client SESAPI }

// NewSESDriver sends through the given client.
func NewSESDriver(client SESAPI) Driver { return &sesDriver{client: client} }

func newSESDriver(ctx context.Context, options DriverOptions) (Driver, error) {
	var loaders []func(*config.LoadOptions) error
	if options.Region != "" {
		loaders = append(loaders, config.WithRegion(options.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	return NewSESDriver(sesv2.NewFromConfig(cfg)), nil
}

func content(data string) *types.Content {
	return &types.Content{Data: aws.String(data), Charset: aws.String("UTF-8")}
}

func (d *sesDriver) Send(ctx context.Context, m Checked) (string, error) {
	destination := &types.Destination{ToAddresses: m.To}
	if len(m.Cc) > 0 {
		destination.CcAddresses = m.Cc
	}
	if len(m.Bcc) > 0 {
		destination.BccAddresses = m.Bcc
	}
	body := &types.Body{}
	if m.Text != "" {
		body.Text = content(m.Text)
	}
	if m.HTML != "" {
		body.Html = content(m.HTML)
	}
	in := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(m.From),
		Destination:      destination,
		Content:          &types.EmailContent{Simple: &types.Message{Subject: content(m.Subject), Body: body}},
	}
	if len(m.ReplyTo) > 0 {
		in.ReplyToAddresses = m.ReplyTo
	}
	if len(m.Tags) > 0 {
		names := make([]string, 0, len(m.Tags))
		for name := range m.Tags {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			in.EmailTags = append(in.EmailTags, types.MessageTag{Name: aws.String(name), Value: aws.String(m.Tags[name])})
		}
	}
	if m.ConfigurationSet != "" {
		in.ConfigurationSetName = aws.String(m.ConfigurationSet)
	}
	out, err := d.client.SendEmail(ctx, in)
	if err != nil {
		return "", err
	}
	if out.MessageId == nil || *out.MessageId == "" {
		return "", fmt.Errorf("SES accepted the message to %s but returned no message id", strings.Join(m.To, ", "))
	}
	return *out.MessageId, nil
}
