package aws

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	tableAttempts = 60
	tableWait     = 5 * time.Second
)

type DynamoDBAPI interface {
	CreateTable(ctx context.Context, in *dynamodb.CreateTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.CreateTableOutput, error)
	DescribeTable(ctx context.Context, in *dynamodb.DescribeTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
	UpdateTable(ctx context.Context, in *dynamodb.UpdateTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateTableOutput, error)
	DeleteTable(ctx context.Context, in *dynamodb.DeleteTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.DeleteTableOutput, error)
	DescribeTimeToLive(ctx context.Context, in *dynamodb.DescribeTimeToLiveInput, opts ...func(*dynamodb.Options)) (*dynamodb.DescribeTimeToLiveOutput, error)
	UpdateTimeToLive(ctx context.Context, in *dynamodb.UpdateTimeToLiveInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateTimeToLiveOutput, error)
	ListTagsOfResource(ctx context.Context, in *dynamodb.ListTagsOfResourceInput, opts ...func(*dynamodb.Options)) (*dynamodb.ListTagsOfResourceOutput, error)
}

func (c *clients) dynamodb() DynamoDBAPI {
	return clientOf(c, "dynamodb", "", func(cfg awssdk.Config) DynamoDBAPI { return dynamodb.NewFromConfig(cfg) })
}

var tableKeyTypes = map[string]types.ScalarAttributeType{"string": types.ScalarAttributeTypeS, "number": types.ScalarAttributeTypeN, "binary": types.ScalarAttributeTypeB}

type tableWanted struct {
	partitionKey, sortKey, ttlAttribute string
	partitionType, sortType             types.ScalarAttributeType
	allowDestroy                        bool
}

func tableWantedOf(options map[string]string) tableWanted {
	kind := func(key string) types.ScalarAttributeType {
		if t, ok := tableKeyTypes[options[key]]; ok {
			return t
		}
		return types.ScalarAttributeTypeS
	}
	return tableWanted{
		partitionKey: options["partition_key"], sortKey: options["sort_key"], ttlAttribute: options["ttl_attribute"],
		partitionType: kind("partition_key_type"), sortType: kind("sort_key_type"), allowDestroy: options["allow_destroy"] == "true",
	}
}

func (w tableWanted) keySchema() []types.KeySchemaElement {
	schema := []types.KeySchemaElement{{AttributeName: &w.partitionKey, KeyType: types.KeyTypeHash}}
	if w.sortKey != "" {
		schema = append(schema, types.KeySchemaElement{AttributeName: &w.sortKey, KeyType: types.KeyTypeRange})
	}
	return schema
}

func (w tableWanted) attributes() []types.AttributeDefinition {
	defs := []types.AttributeDefinition{{AttributeName: &w.partitionKey, AttributeType: w.partitionType}}
	if w.sortKey != "" {
		defs = append(defs, types.AttributeDefinition{AttributeName: &w.sortKey, AttributeType: w.sortType})
	}
	return defs
}

// keyDifferences lists key attributes and types DynamoDB cannot change.
func keyDifferences(table *types.TableDescription, w tableWanted) []string {
	kinds := map[string]types.ScalarAttributeType{}
	for _, def := range table.AttributeDefinitions {
		kinds[awssdk.ToString(def.AttributeName)] = def.AttributeType
	}
	live := map[types.KeyType]string{}
	for _, k := range table.KeySchema {
		live[k.KeyType] = awssdk.ToString(k.AttributeName)
	}
	var out []string
	check := func(role string, keyType types.KeyType, want string, wantType types.ScalarAttributeType) {
		have := live[keyType]
		switch {
		case have != want && have == "":
			out = append(out, fmt.Sprintf("it has no %s key (config: %s)", role, want))
		case have != want && want == "":
			out = append(out, fmt.Sprintf("it has the %s key %s (config: none)", role, have))
		case have != want:
			out = append(out, fmt.Sprintf("the %s key is %s (config: %s)", role, have, want))
		case want != "" && kinds[have] != wantType:
			out = append(out, fmt.Sprintf("the %s key %s is of type %s (config: %s)", role, have, kinds[have], wantType))
		}
	}
	check("partition", types.KeyTypeHash, w.partitionKey, w.partitionType)
	check("sort", types.KeyTypeRange, w.sortKey, w.sortType)
	return out
}

func tableOutputs(table *types.TableDescription) apply.Outputs {
	return apply.Out("arn", awssdk.ToString(table.TableArn), "name", awssdk.ToString(table.TableName))
}

func dynamoTags(c *clients, name string) []types.Tag {
	if c.tagger == nil {
		return nil
	}
	var tags []types.Tag
	for _, tag := range c.tagger(name) {
		tags = append(tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
	}
	return tags
}

type dynamoDBDriver struct{ c *clients }

func (d dynamoDBDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete table "%s": it holds data. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d dynamoDBDriver) describe(ctx context.Context, name string) (*types.TableDescription, error) {
	out, err := d.c.dynamodb().DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: &name})
	if err != nil {
		if isCode(err, "ResourceNotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	return out.Table, nil
}

func (d dynamoDBDriver) active(ctx context.Context, name string) (*types.TableDescription, error) {
	for attempt := 0; attempt < tableAttempts; attempt++ {
		table, err := d.describe(ctx, name)
		if err != nil {
			return nil, err
		}
		if table == nil {
			return nil, fmt.Errorf(`Table "%s" disappeared while waiting for it`, name)
		}
		switch table.TableStatus {
		case types.TableStatusActive:
			return table, nil
		case types.TableStatusDeleting:
			return nil, fmt.Errorf(`Table "%s" is being deleted; run apply again once it is gone`, name)
		case types.TableStatusInaccessibleEncryptionCredentials, types.TableStatusArchived:
			return nil, fmt.Errorf(`Table "%s" is %s and cannot be used`, name, table.TableStatus)
		}
		if err := d.c.sleep(ctx, tableWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf(`Table "%s" is still not ACTIVE after %d seconds; run apply again`, name, int(tableAttempts*tableWait/time.Second))
}

// ttlOf is the TTL status and its attribute.
func (d dynamoDBDriver) ttlOf(ctx context.Context, name string) (types.TimeToLiveStatus, string, error) {
	out, err := d.c.dynamodb().DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{TableName: &name})
	if err != nil {
		return "", "", err
	}
	if out.TimeToLiveDescription == nil {
		return types.TimeToLiveStatusDisabled, "", nil
	}
	desc := out.TimeToLiveDescription
	return desc.TimeToLiveStatus, awssdk.ToString(desc.AttributeName), nil
}

func (d dynamoDBDriver) setTTL(ctx context.Context, name, attribute string, enabled bool) error {
	_, err := d.c.dynamodb().UpdateTimeToLive(ctx, &dynamodb.UpdateTimeToLiveInput{
		TableName: &name, TimeToLiveSpecification: &types.TimeToLiveSpecification{AttributeName: &attribute, Enabled: &enabled},
	})
	return err
}

// convergeTTL never switches attributes: AWS allows one change per hour.
func (d dynamoDBDriver) convergeTTL(ctx context.Context, name, want string) error {
	status, attribute, err := d.ttlOf(ctx, name)
	if err != nil {
		return err
	}
	on := status == types.TimeToLiveStatusEnabled || status == types.TimeToLiveStatusEnabling
	switch {
	case want == "":
		if !on {
			return nil
		}
		if err := d.setTTL(ctx, name, attribute, false); err != nil {
			return err
		}
		d.c.logf(fmt.Sprintf("disabled TTL on %s attribute %s", name, attribute))
		return nil
	case on && attribute == want:
		return nil
	case on:
		return fmt.Errorf(`Table "%s": TTL is on attribute "%s" and AWS allows one TTL change per hour, so cloudgear does not switch it to "%s" in place. Remove ttl_attribute and apply, then declare the new attribute an hour later`, name, attribute, want)
	case status == types.TimeToLiveStatusDisabling:
		return fmt.Errorf(`Table "%s": TTL is being disabled and AWS allows one TTL change per hour; apply again later to enable "%s"`, name, want)
	}
	if err := d.setTTL(ctx, name, want, true); err != nil {
		return err
	}
	d.c.logf(fmt.Sprintf("enabled TTL on %s attribute %s", name, want))
	return nil
}

func (d dynamoDBDriver) ownedTable(ctx context.Context, arn *string) (bool, error) {
	have := map[string]string{}
	input := &dynamodb.ListTagsOfResourceInput{ResourceArn: arn}
	for {
		out, err := d.c.dynamodb().ListTagsOfResource(ctx, input)
		if err != nil {
			return false, err
		}
		for _, tag := range out.Tags {
			have[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
		}
		if out.NextToken == nil {
			return d.c.owned(have), nil
		}
		input.NextToken = out.NextToken
	}
}

// adopting takes over an existing table only if tagged by cloudgear.
func (d dynamoDBDriver) ensure(ctx context.Context, entry plan.DesiredEntry, adopting bool) (apply.Outputs, error) {
	want := tableWantedOf(optionMap(entry.Spec))
	name := entry.PhysicalName
	api := d.c.dynamodb()
	existing, err := d.describe(ctx, name)
	if err != nil {
		return nil, err
	}
	created := false
	outputs := apply.Out("name", name)
	fail := func(err error) (apply.Outputs, error) {
		if created {
			return nil, &apply.PartialError{Cause: err, Outputs: outputs}
		}
		return nil, err
	}
	if existing != nil {
		if existing.TableStatus == types.TableStatusDeleting {
			return nil, fmt.Errorf(`Table "%s" is being deleted; run apply again once it is gone`, name)
		}
		if adopting {
			ours, err := d.ownedTable(ctx, existing.TableArn)
			if err != nil {
				return nil, err
			}
			if !ours {
				return nil, notOwned("Table", name)
			}
		}
		if problems := keyDifferences(existing, want); len(problems) > 0 {
			return nil, fmt.Errorf(`Table "%s" already exists but %s; DynamoDB cannot change keys in place, so migrate the data by hand and use a new name`, name, strings.Join(problems, " and "))
		}
		d.c.logf("adopted existing table " + name)
	} else {
		_, err := api.CreateTable(ctx, &dynamodb.CreateTableInput{
			TableName: &name, AttributeDefinitions: want.attributes(), KeySchema: want.keySchema(), BillingMode: types.BillingModePayPerRequest,
			DeletionProtectionEnabled: awssdk.Bool(!want.allowDestroy), Tags: dynamoTags(d.c, entry.Name),
		})
		if err != nil {
			if !isCode(err, "ResourceInUseException") {
				return nil, err
			}
		} else {
			created = true
			d.c.logf("created table " + name)
		}
	}
	table, err := d.active(ctx, name)
	if err != nil {
		return fail(err)
	}
	outputs = tableOutputs(table)
	if existing != nil {
		onDemand := table.BillingModeSummary != nil && table.BillingModeSummary.BillingMode == types.BillingModePayPerRequest
		protected := awssdk.ToBool(table.DeletionProtectionEnabled)
		if !onDemand || protected == want.allowDestroy {
			input := &dynamodb.UpdateTableInput{TableName: &name, DeletionProtectionEnabled: awssdk.Bool(!want.allowDestroy)}
			if !onDemand {
				input.BillingMode = types.BillingModePayPerRequest
			}
			if _, err := api.UpdateTable(ctx, input); err != nil {
				return nil, err
			}
			d.c.logf("updated table " + name)
			if table, err = d.active(ctx, name); err != nil {
				return nil, err
			}
			outputs = tableOutputs(table)
		}
	}
	if err := d.convergeTTL(ctx, name, want.ttlAttribute); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return outputs, nil
}

func (d dynamoDBDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, true)
}

func (d dynamoDBDriver) Update(ctx context.Context, entry plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, false)
}

func (d dynamoDBDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return errors.New(reason)
	}
	name := current.PhysicalName
	table, err := d.describe(ctx, name)
	if err != nil || table == nil {
		return err
	}
	api := d.c.dynamodb()
	if table.TableStatus != types.TableStatusDeleting {
		// A cancel here would leave the table unprotected.
		call := context.WithoutCancel(ctx)
		if awssdk.ToBool(table.DeletionProtectionEnabled) {
			if _, err := api.UpdateTable(call, &dynamodb.UpdateTableInput{TableName: &name, DeletionProtectionEnabled: awssdk.Bool(false)}); err != nil {
				return ignoreCode(err, "ResourceNotFoundException")
			}
		}
		if _, err := api.DeleteTable(call, &dynamodb.DeleteTableInput{TableName: &name}); err != nil {
			return ignoreCode(err, "ResourceNotFoundException")
		}
		d.c.logf("deleting table " + name)
	}
	for attempt := 0; attempt < tableAttempts; attempt++ {
		gone, err := d.describe(ctx, name)
		if err != nil {
			return err
		}
		if gone == nil {
			d.c.logf("deleted table " + name)
			return nil
		}
		if err := d.c.sleep(ctx, tableWait); err != nil {
			return err
		}
	}
	return fmt.Errorf(`Table "%s" is still being deleted after %d seconds; run apply again`, name, int(tableAttempts*tableWait/time.Second))
}
