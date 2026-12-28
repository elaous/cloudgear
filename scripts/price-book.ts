// Rebuilds cli/internal/cost/prices/aws-us-east-1.json from the public AWS Price List API.
import { writeFileSync } from "node:fs";

const base = "https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws";
const out = new URL("../cli/internal/cost/prices/aws-us-east-1.json", import.meta.url);

interface Offer {
  publicationDate: string;
  products: Record<string, { attributes: Record<string, string> }>;
  terms: { OnDemand: Record<string, Record<string, { priceDimensions: Record<string, { beginRange?: string; pricePerUnit: { USD?: string } }> }>> };
}

const offers = new Map<string, Offer>();
let published = "";

async function offer(service: string, scope = "us-east-1/"): Promise<Offer> {
  const url = `${base}/${service}/current/${scope}index.json`;
  let found = offers.get(url);
  if (!found) {
    const response = await fetch(url);
    if (!response.ok) throw new Error(`${url}: ${response.status}`);
    found = (await response.json()) as Offer;
    offers.set(url, found);
    if (found.publicationDate > published) published = found.publicationDate;
  }
  return found;
}

function first(found: Offer, what: string, usagetype: string, operation?: string, begin = "0"): number {
  const prices = new Set<number>();
  for (const [sku, product] of Object.entries(found.products)) {
    const attributes = product.attributes;
    if (attributes.usagetype !== usagetype || (operation !== undefined && attributes.operation !== operation)) continue;
    for (const term of Object.values(found.terms.OnDemand[sku] ?? {})) {
      for (const dimension of Object.values(term.priceDimensions)) {
        if ((dimension.beginRange ?? "0") === begin) prices.add(Number(dimension.pricePerUnit.USD));
      }
    }
  }
  if (prices.size !== 1) throw new Error(`${what}: ${prices.size} prices for ${usagetype}`);
  return [...prices][0]!;
}

// The EC2 offer is too large to parse whole, so its CSV is read line by line.
async function ec2(patterns: Record<string, string>): Promise<Record<string, number>> {
  const url = `${base}/AmazonEC2/current/us-east-1/index.csv`;
  const response = await fetch(url);
  if (!response.ok || !response.body) throw new Error(`${url}: ${response.status}`);
  const found: Record<string, number> = {};
  const decoder = new TextDecoder();
  let rest = "";
  const read = (line: string) => {
    const fields = line.split('","');
    if (fields[3] !== "OnDemand") return;
    for (const [key, description] of Object.entries(patterns)) {
      if (fields[4]!.endsWith(` per ${description}`)) found[key] = Number(fields[9]);
    }
  };
  for await (const chunk of response.body) {
    const lines = (rest + decoder.decode(chunk, { stream: true })).split("\n");
    rest = lines.pop()!;
    lines.forEach(read);
  }
  read(rest);
  for (const key of Object.keys(patterns)) {
    if (found[key] === undefined) throw new Error(`no EC2 price for ${key}`);
  }
  return found;
}

const usd: Record<string, number> = {};
const set = async (key: string, service: string, usagetype: string, operation?: string, scope?: string, begin?: string) => {
  usd[key] = first(await offer(service, scope), key, usagetype, operation, begin);
};

await set("lambda.request", "AWSLambda", "Request");
await set("lambda.gbSecond.x86_64", "AWSLambda", "Lambda-GB-Second");
await set("lambda.gbSecond.arm64", "AWSLambda", "Lambda-GB-Second-ARM");
await set("s3.write", "AmazonS3", "Requests-Tier1");
await set("s3.read", "AmazonS3", "Requests-Tier2");
await set("dynamodb.write", "AmazonDynamoDB", "WriteRequestUnits", "PayPerRequestThroughput");
await set("dynamodb.read", "AmazonDynamoDB", "ReadRequestUnits", "PayPerRequestThroughput");
await set("kms.request", "awskms", "us-east-1-KMS-Requests");
await set("secretsmanager.request", "AWSSecretsManager", "USE1-AWSSecretsManagerAPIRequest");
await set("secretsmanager.secretMonth", "AWSSecretsManager", "USE1-AWSSecretsManager-Secrets");
await set("httpapi.request", "AmazonApiGateway", "USE1-ApiGatewayHttpRequest");
await set("cloudfront.httpsRequest", "AmazonCloudFront", "US-Requests-Tier2-HTTPS", undefined, "");
// The range from 0 is the free tier.
await set("cloudfront.functionExecution", "AmazonCloudFront", "Executions-CloudFrontFunctions", undefined, "", "2000000");
await set("kinesis.shardHour", "AmazonKinesis", "Storage-ShardHour");
await set("kinesis.onDemandStreamHour", "AmazonKinesis", "OnDemand-StreamHour");
await set("route53.zoneMonth", "AmazonRoute53", "HostedZone", undefined, "");
await set("rds.gp3.gbMonth", "AmazonRDS", "RDS:GP3-Storage", "CreateDBInstance:0014");

const engines = { valkey: "CreateCacheCluster:Valkey", redis: "CreateCacheCluster:0002", memcached: "CreateCacheCluster:0001" };
for (const size of ["micro", "small", "medium"]) {
  await set(`rds.db.t4g.${size}.hour`, "AmazonRDS", `InstanceUsage:db.t4g.${size}`, "CreateDBInstance:0014");
  for (const [engine, operation] of Object.entries(engines)) {
    await set(`elasticache.${engine}.cache.t4g.${size}.hour`, "AmazonElastiCache", `NodeUsage:cache.t4g.${size}`, operation);
  }
}
const patterns: Record<string, string> = {
  "ec2.gp3.gbMonth": "GB-month of General Purpose (gp3) provisioned storage - US East (N. Virginia)",
};
for (const size of ["micro", "small", "medium"]) patterns[`ec2.t4g.${size}.hour`] = `On Demand Linux t4g.${size} Instance Hour`;
Object.assign(usd, await ec2(patterns));

const sorted = Object.fromEntries(Object.entries(usd).sort(([a], [b]) => (a < b ? -1 : 1)));
const book = { region: "us-east-1", effective: published.slice(0, 10), usd: sorted };
writeFileSync(out, `${JSON.stringify(book, null, 2)}\n`);
console.log(`wrote ${Object.keys(sorted).length} prices published ${published.slice(0, 10)}`);
