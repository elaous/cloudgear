package table

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// DynamoDBAPI is the part of the DynamoDB client the driver uses.
type DynamoDBAPI interface {
	GetItem(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(ctx context.Context, in *dynamodb.PutItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	DeleteItem(ctx context.Context, in *dynamodb.DeleteItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
}

type dynamoDBDriver struct {
	client DynamoDBAPI
	table  string
	schema Schema
}

// NewDynamoDBDriver drives a table through the given client.
func NewDynamoDBDriver(client DynamoDBAPI, options DriverOptions) Driver {
	return &dynamoDBDriver{client: client, table: options.TableName, schema: options.Schema}
}

func newDynamoDBDriver(ctx context.Context, options DriverOptions) (Driver, error) {
	var loaders []func(*config.LoadOptions) error
	if options.Region != "" {
		loaders = append(loaders, config.WithRegion(options.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	return NewDynamoDBDriver(dynamodb.NewFromConfig(cfg), options), nil
}

func (d *dynamoDBDriver) keyAttributes(key Key) (map[string]types.AttributeValue, error) {
	partition, err := attributevalue.Marshal(key.Partition)
	if err != nil {
		return nil, err
	}
	out := map[string]types.AttributeValue{d.schema.PartitionKey: partition}
	if d.schema.SortKey != "" {
		sort, err := attributevalue.Marshal(key.Sort)
		if err != nil {
			return nil, err
		}
		out[d.schema.SortKey] = sort
	}
	return out, nil
}

func (d *dynamoDBDriver) keyOf(attributes map[string]types.AttributeValue) (*Key, error) {
	var item Item
	if err := attributevalue.UnmarshalMap(attributes, &item); err != nil {
		return nil, err
	}
	key := &Key{Partition: item[d.schema.PartitionKey]}
	if d.schema.SortKey != "" {
		key.Sort = item[d.schema.SortKey]
	}
	return key, nil
}

func (d *dynamoDBDriver) Get(ctx context.Context, key Key) (Item, bool, error) {
	attributes, err := d.keyAttributes(key)
	if err != nil {
		return nil, false, err
	}
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(d.table), Key: attributes, ConsistentRead: aws.Bool(true)})
	if err != nil {
		return nil, false, err
	}
	if len(out.Item) == 0 {
		return nil, false, nil
	}
	var item Item
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return nil, false, err
	}
	return item, true, nil
}

func (d *dynamoDBDriver) Put(ctx context.Context, item Item, ifNotExists bool) (bool, error) {
	attributes, err := attributevalue.MarshalMap(item)
	if err != nil {
		return false, err
	}
	input := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: attributes}
	if ifNotExists {
		input.ConditionExpression = aws.String("attribute_not_exists(#pk)")
		input.ExpressionAttributeNames = map[string]string{"#pk": d.schema.PartitionKey}
	}
	if _, err := d.client.PutItem(ctx, input); err != nil {
		var failed *types.ConditionalCheckFailedException
		if ifNotExists && errors.As(err, &failed) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (d *dynamoDBDriver) Delete(ctx context.Context, key Key) error {
	attributes, err := d.keyAttributes(key)
	if err != nil {
		return err
	}
	_, err = d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: aws.String(d.table), Key: attributes})
	return err
}

func (d *dynamoDBDriver) Query(ctx context.Context, input QueryInput) (QueryResult, error) {
	partition, err := attributevalue.Marshal(input.Partition)
	if err != nil {
		return QueryResult{}, err
	}
	names := map[string]string{"#pk": d.schema.PartitionKey}
	values := map[string]types.AttributeValue{":pk": partition}
	condition := "#pk = :pk"
	if input.SortBeginsWith != "" && d.schema.SortKey != "" {
		names["#sk"] = d.schema.SortKey
		values[":prefix"] = &types.AttributeValueMemberS{Value: input.SortBeginsWith}
		condition += " AND begins_with(#sk, :prefix)"
	}
	query := &dynamodb.QueryInput{
		TableName:                 aws.String(d.table),
		KeyConditionExpression:    aws.String(condition),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
		ConsistentRead:            aws.Bool(true),
		ScanIndexForward:          aws.Bool(!input.Descending),
	}
	if input.Limit > 0 {
		query.Limit = aws.Int32(int32(input.Limit))
	}
	if input.StartAfter != nil {
		if query.ExclusiveStartKey, err = d.keyAttributes(*input.StartAfter); err != nil {
			return QueryResult{}, err
		}
	}
	out, err := d.client.Query(ctx, query)
	if err != nil {
		return QueryResult{}, err
	}
	result := QueryResult{Items: make([]Item, 0, len(out.Items))}
	for _, attributes := range out.Items {
		var item Item
		if err := attributevalue.UnmarshalMap(attributes, &item); err != nil {
			return QueryResult{}, err
		}
		result.Items = append(result.Items, item)
	}
	if len(out.LastEvaluatedKey) > 0 {
		if result.Next, err = d.keyOf(out.LastEvaluatedKey); err != nil {
			return QueryResult{}, err
		}
	}
	return result, nil
}
