import { debug, errorSummary } from "@cloudgear/debug";
import { DEFAULT_TTL, relativeName, withTrailingDot, type DnsDriver, type DnsRecord, type DnsRecordType } from "../driver";

const API = "https://api.vercel.com";
// Vercel record TTL bounds.
const MIN_TTL = 60;
const MAX_TTL = 2_147_483_647;
const PAGE_SIZE = 100;
const MAX_PAGES = 100;
const MAX_BODY_BYTES = 4 << 20;

export interface VercelOptions {
  // Falls back to VERCEL_TOKEN, VERCEL_TEAM_ID, VERCEL_TEAM_SLUG.
  token?: string;
  teamId?: string;
  teamSlug?: string;
  fetch?: typeof fetch;
}

interface VercelRecord {
  id: string;
  name: string;
  type: string;
  value: string;
  ttl?: number;
}

// One record per value; reconcile by id.
export class VercelDnsDriver implements DnsDriver {
  constructor(
    private readonly zone: string,
    private readonly options: VercelOptions = {},
  ) {}

  async upsert(record: DnsRecord) {
    const wanted = distinct(record.type, record.values);
    if (wanted.length === 0) throw new Error(`Vercel needs at least one value for ${record.type} ${record.name}`);
    const ttl = Math.min(MAX_TTL, Math.max(MIN_TTL, record.ttl ?? DEFAULT_TTL));
    const name = recordName(record.name, this.zone);
    const existing = (await this.list()).filter((r) => r.type === record.type && r.name === name);
    const spare = [...existing];
    const unmatched: string[] = [];
    for (const value of wanted) {
      const at = spare.findIndex((r) => valueKey(record.type, r.value) === valueKey(record.type, value));
      if (at < 0) {
        unmatched.push(value);
        continue;
      }
      const [found] = spare.splice(at, 1);
      if (found!.ttl !== undefined && found!.ttl !== ttl) await this.call("PATCH", `/v1/domains/records/${encodeURIComponent(found!.id)}`, { value: found!.value, ttl });
    }
    for (const value of unmatched) {
      const reused = spare.shift();
      if (reused) await this.call("PATCH", `/v1/domains/records/${encodeURIComponent(reused.id)}`, { value, ttl });
      else await this.call("POST", `/v2/domains/${encodeURIComponent(this.zone)}/records`, { type: record.type, name, value, ttl });
    }
    for (const extra of spare) await this.delete(extra.id);
  }

  async remove(name: string, type: DnsRecordType) {
    const target = recordName(name, this.zone);
    for (const found of (await this.list()).filter((r) => r.type === type && r.name === target)) await this.delete(found.id);
  }

  async get(name: string, type: DnsRecordType): Promise<DnsRecord | null> {
    const target = recordName(name, this.zone);
    const found = (await this.list()).filter((r) => r.type === type && r.name === target);
    if (found.length === 0) return null;
    return { name, type, values: found.map((r) => r.value), ttl: found[0]!.ttl };
  }

  private delete(id: string) {
    return this.call("DELETE", `/v2/domains/${encodeURIComponent(this.zone)}/records/${encodeURIComponent(id)}`, undefined, [404]);
  }

  private async list(): Promise<VercelRecord[]> {
    const path = `/v5/domains/${encodeURIComponent(this.zone)}/records`;
    const all: VercelRecord[] = [];
    let until: number | undefined;
    for (let page = 0; page < MAX_PAGES; page++) {
      const res = await this.call("GET", path, undefined, [], { limit: String(PAGE_SIZE), ...(until === undefined ? {} : { until: String(until) }) });
      const body = JSON.parse(await readBounded(res)) as { records?: unknown[]; pagination?: { next?: number | null } } | string;
      if (typeof body !== "object" || body === null || !Array.isArray(body.records)) throw new Error(`Vercel GET ${path} failed: unexpected response`);
      for (const raw of body.records) {
        const r = raw as { id: string; name?: string; type: string; value: string; ttl?: number };
        all.push({ id: r.id, name: apexName(r.name ?? ""), type: r.type, value: r.value, ttl: r.ttl });
      }
      const next = body.pagination?.next;
      if (typeof next !== "number") return all;
      if (next === until) throw new Error(`Vercel GET ${path} failed: pagination did not advance`);
      until = next;
    }
    throw new Error(`Vercel GET ${path} failed: more than ${MAX_PAGES} pages of records`);
  }

  private async call(method: string, path: string, body?: unknown, tolerate: number[] = [], query: Record<string, string> = {}) {
    const params = new URLSearchParams(query);
    const teamId = this.options.teamId ?? process.env.VERCEL_TEAM_ID;
    const teamSlug = this.options.teamSlug ?? process.env.VERCEL_TEAM_SLUG;
    if (teamId) params.set("teamId", teamId);
    else if (teamSlug) params.set("slug", teamSlug);
    const qs = params.size > 0 ? `?${params}` : "";
    const started = performance.now();
    let res: Response;
    try {
      res = await (this.options.fetch ?? fetch)(`${API}${path}${qs}`, {
        method,
        signal: AbortSignal.timeout(30_000),
        redirect: "manual",
        headers: { ...this.auth(), "content-type": "application/json", accept: "application/json" },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch (err) {
      debug("vercel", `${method} ${path} failed (${Math.round(performance.now() - started)}ms): ${errorSummary(err)}`);
      throw err;
    }
    debug("vercel", `${method} ${path} -> ${res.status} (${Math.round(performance.now() - started)}ms)`, { tolerated: tolerate });
    if (!res.ok && !tolerate.includes(res.status)) {
      throw new Error(`Vercel ${method} ${path} failed: ${res.status} ${(await readBounded(res)).slice(0, 300)}`);
    }
    if (method !== "GET") await res.body?.cancel();
    return res;
  }

  private auth(): Record<string, string> {
    const token = this.options.token ?? process.env.VERCEL_TOKEN;
    if (token) return { authorization: `Bearer ${token}` };
    throw new Error("Vercel credentials missing: set VERCEL_TOKEN (access token)");
  }
}

// Apex is "", otherwise relative to the zone.
function recordName(name: string, zone: string): string {
  const relative = relativeName(name, zone);
  return relative === "@" ? "" : relative;
}

function apexName(name: string): string {
  return name === "@" ? "" : name.toLowerCase();
}

function distinct(type: DnsRecordType, values: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const value of values.map((v) => format(type, v))) {
    const key = valueKey(type, value);
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(value);
  }
  return out;
}

function format(type: DnsRecordType, value: string): string {
  if (type === "CNAME") return withTrailingDot(value);
  if (type === "TXT") return unquoteTxt(refuseSegments(value));
  return value;
}

function valueKey(type: DnsRecordType | string, value: string): string {
  if (type === "TXT") return unquoteTxt(value);
  return value.trim().toLowerCase().replace(/\.$/, "");
}

// Vercel stores TXT text unquoted; segments cannot be joined reliably.
function refuseSegments(value: string): string {
  if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) {
    const inner = value.slice(1, -1);
    for (let i = 0; i < inner.length; i++) {
      if (inner[i] === "\\") i++;
      else if (inner[i] === '"') throw new Error("Vercel cannot store a TXT value of several quoted segments; give one string");
    }
  }
  return value;
}

// Vercel stores TXT text unquoted.
function unquoteTxt(value: string): string {
  return value.length >= 2 && value.startsWith('"') && value.endsWith('"') ? value.slice(1, -1).replace(/\\"/g, '"') : value;
}

async function readBounded(res: Response): Promise<string> {
  const reader = res.body?.getReader();
  if (!reader) return "";
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > MAX_BODY_BYTES) {
      await reader.cancel();
      throw new Error("Vercel response is too large");
    }
    chunks.push(value);
  }
  return new TextDecoder().decode(Buffer.concat(chunks));
}

export const createVercelDriver = (zone: string, options: { token?: string } = {}): DnsDriver => new VercelDnsDriver(zone, { token: options.token });
