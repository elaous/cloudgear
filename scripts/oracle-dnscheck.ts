// Records what `checkDns` answers for scripted DNS tables, for the Go port to match.
// Usage: bun scripts/oracle-dnscheck.ts <out-file>
import fs from "node:fs";
import path from "node:path";
import { checkDns, formatDnsCheck, type DnsLookup } from "../src/dnscheck";
import type { PlannedAction } from "../src/deploy/plan";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-dnscheck.ts <out-file>");

type Answer = string[] | string; // a string is an error message
interface Tables {
  nameservers: Record<string, Answer>;
  records: Record<string, Answer>;
  // Parents under which any name answers.
  wildcards?: string[];
}
interface Case {
  name: string;
  actions: { op: string; type: string; domain?: string; dns_zone?: string }[];
  tables: Tables;
}

const lookupOf = (tables: Tables): DnsLookup => {
  const answer = (table: Record<string, Answer>, key: string): string[] => {
    const found = table[key] ?? [];
    if (typeof found === "string") throw new Error(found);
    return found;
  };
  return {
    async records(host) {
      const probe = /^cloudgear-probe-[a-z0-9]+\.(.+)$/.exec(host);
      if (probe && tables.wildcards?.includes(probe[1]!)) return ["198.51.100.1"];
      return answer(tables.records, host);
    },
    async nameservers(zone) {
      return answer(tables.nameservers, zone);
    },
  };
};

const root = { ".": ["a.root-servers.net"] };
const cases: Case[] = [
  { name: "no dns entries", actions: [{ op: "create", type: "@aws.S3" }], tables: { nameservers: {}, records: {} } },
  { name: "delegated zone", actions: [{ op: "create", type: "@aws.Certificate", domain: "www.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1.example.com"] }, records: {} } },
  { name: "zone delegated by a parent", actions: [{ op: "create", type: "@aws.Certificate", domain: "a.b.example.com", dns_zone: "b.example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: {} } },
  { name: "zone not delegated", actions: [{ op: "create", type: "@aws.Certificate", domain: "www.example.org", dns_zone: "example.org" }], tables: { nameservers: root, records: {} } },
  { name: "no resolver", actions: [{ op: "create", type: "@aws.Certificate", domain: "www.example.com", dns_zone: "example.com" }], tables: { nameservers: {}, records: {} } },
  { name: "resolver error", actions: [{ op: "create", type: "@aws.Certificate", domain: "www.example.com", dns_zone: "example.com" }], tables: { nameservers: { ".": "queryNs ETIMEOUT ." }, records: {} } },
  { name: "zone lookup error", actions: [{ op: "create", type: "@aws.Certificate", domain: "www.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": "boom" }, records: {} } },
  { name: "host already resolves", actions: [{ op: "create", type: "@aws.CloudFront", domain: "cdn.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "cdn.example.com": ["old.cdn.net", "192.0.2.1"] } } },
  { name: "api already resolves", actions: [{ op: "create", type: "@aws.ApiGateway", domain: "api.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "api.example.com": ["192.0.2.9"] } } },
  { name: "wildcard record", actions: [{ op: "create", type: "@gcp.CloudCdn", domain: "cdn.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "cdn.example.com": ["192.0.2.1"] }, wildcards: ["example.com"] } },
  { name: "host lookup error", actions: [{ op: "create", type: "@aws.CloudFront", domain: "cdn.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "cdn.example.com": "SERVFAIL" } } },
  { name: "update does not check hosts", actions: [{ op: "update", type: "@aws.CloudFront", domain: "cdn.example.com", dns_zone: "example.com" }], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "cdn.example.com": ["192.0.2.1"] } } },
  { name: "delete is not checked", actions: [{ op: "delete", type: "@aws.CloudFront", domain: "cdn.example.com", dns_zone: "example.org" }], tables: { nameservers: {}, records: {} } },
  { name: "many hosts and zones in sorted order", actions: [
      { op: "create", type: "@aws.CloudFront", domain: "z.example.com", dns_zone: "example.com" },
      { op: "create", type: "@aws.ApiGateway", domain: "B.example.com", dns_zone: "b.example" },
      { op: "create", type: "@aws.CloudFront", domain: "a.example.com", dns_zone: "example.com" },
      { op: "create", type: "@aws.CloudFront", domain: "a.example.com", dns_zone: "example.com" },
    ], tables: { nameservers: { ...root, "example.com": ["ns1"] }, records: { "z.example.com": ["1.1.1.1"], "B.example.com": ["2.2.2.2"], "a.example.com": ["3.3.3.3"] } } },
  { name: "single label host", actions: [{ op: "create", type: "@aws.CloudFront", domain: "localhost", dns_zone: "" }], tables: { nameservers: root, records: { localhost: ["127.0.0.1"] } } },
];

const results = [];
for (const c of cases) {
  const actions = c.actions.map((a) => ({ op: a.op, type: a.type, desired: { spec: { ...(a.domain ? { domain: a.domain } : {}), ...(a.dns_zone ? { dns_zone: a.dns_zone } : {}) } } })) as unknown as PlannedAction[];
  const check = await checkDns(actions, lookupOf(c.tables));
  results.push({ ...c, expected: { problems: check.problems, unchecked: check.unchecked, text: formatDnsCheck(check) } });
}
fs.mkdirSync(path.dirname(out), { recursive: true });
fs.writeFileSync(out, `${JSON.stringify(results, null, 2)}\n`);
console.log(`${results.length} cases`);
