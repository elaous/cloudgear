import { DynamoDBClient } from "@aws-sdk/client-dynamodb";
import { DeleteCommand, DynamoDBDocumentClient, GetCommand, PutCommand, QueryCommand } from "@aws-sdk/lib-dynamodb";
import type { Item, QueryInput, QueryResult, TableDriver, TableDriverOptions, TableKey } from "../driver";

interface SendClient {
  send(command: any): Promise<any>;
}

// The client is given in tests; otherwise one is made for the region.
export function createDynamoDbDriver(options: TableDriverOptions, client: SendClient = DynamoDBDocumentClient.from(new DynamoDBClient(options.region ? { region: options.region } : {}), { marshallOptions: { removeUndefinedValues: true } })): TableDriver {
  const { tableName, schema } = options;
  const keyOf = (key: TableKey): Item => ({ [schema.partitionKey]: key.partition, ...(schema.sortKey ? { [schema.sortKey]: key.sort } : {}) });
  const keyFromItem = (item: Item): TableKey => ({ partition: item[schema.partitionKey] as TableKey["partition"], ...(schema.sortKey ? { sort: item[schema.sortKey] as TableKey["partition"] } : {}) });

  return {
    async get(key: TableKey) {
      const out = await client.send(new GetCommand({ TableName: tableName, Key: keyOf(key), ConsistentRead: true }));
      return out.Item as Item | undefined;
    },
    async put(item: Item, ifNotExists: boolean) {
      try {
        await client.send(new PutCommand({ TableName: tableName, Item: item, ...(ifNotExists ? { ConditionExpression: "attribute_not_exists(#pk)", ExpressionAttributeNames: { "#pk": schema.partitionKey } } : {}) }));
        return true;
      } catch (error) {
        if (ifNotExists && (error as { name?: string }).name === "ConditionalCheckFailedException") return false;
        throw error;
      }
    },
    async delete(key: TableKey) {
      await client.send(new DeleteCommand({ TableName: tableName, Key: keyOf(key) }));
    },
    async query(input: QueryInput): Promise<QueryResult> {
      const names: Record<string, string> = { "#pk": schema.partitionKey };
      const values: Record<string, unknown> = { ":pk": input.partition };
      let condition = "#pk = :pk";
      if (input.sortBeginsWith !== undefined && schema.sortKey) {
        names["#sk"] = schema.sortKey;
        values[":prefix"] = input.sortBeginsWith;
        condition += " AND begins_with(#sk, :prefix)";
      }
      const out = await client.send(
        new QueryCommand({
          TableName: tableName,
          KeyConditionExpression: condition,
          ExpressionAttributeNames: names,
          ExpressionAttributeValues: values,
          ConsistentRead: true,
          ScanIndexForward: !input.descending,
          ...(input.limit !== undefined ? { Limit: input.limit } : {}),
          ...(input.startAfter ? { ExclusiveStartKey: keyOf(input.startAfter) } : {}),
        }),
      );
      return { items: (out.Items ?? []) as Item[], ...(out.LastEvaluatedKey ? { next: keyFromItem(out.LastEvaluatedKey as Item) } : {}) };
    },
  };
}
