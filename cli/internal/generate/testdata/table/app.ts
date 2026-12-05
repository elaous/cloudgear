import { FunctionRouter } from "@cloudgear/functions";
import { Table } from "@cloudgear/table";

const orders = new Table("aws", "orders", { partitionKey: "customer", sortKey: "id", sortKeyType: "string", ttlAttribute: "expires", allowDestroy: true });
const unused = new Table("aws", "unused-table", { partitionKey: "id", partitionKeyType: "number" });

export async function place() {
  await orders.put({ customer: "ann", id: "1" });
  return {};
}

new FunctionRouter("aws").url("POST", "/place", place);
