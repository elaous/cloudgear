import fs from "node:fs";
import path from "node:path";
import { normalizeHostname } from "@cloudgear/dns";

export function readDeployedCdn(domain: string): string | undefined {
  const file = process.env.CLOUDGEAR_ENDPOINTS_FILE ?? findUp(process.cwd(), ".cloudgear/endpoints.json");
  if (!file || !fs.existsSync(file)) return undefined;
  try {
    const parsed = JSON.parse(fs.readFileSync(file, "utf8")) as { cdn?: { domain?: string; url?: string }; cdns?: Record<string, { url?: string }>; api?: { domain?: string; url?: string; via?: string } };
    const own = parsed.cdns?.[domain];
    if (own?.url) return own.url;
    if (parsed.cdn?.domain === domain && parsed.cdn.url) return parsed.cdn.url;
    return servesRouter(parsed.api, domain) ? `https://${domain}` : undefined;
  } catch {
    return undefined;
  }
}

// Same test as the router's: `via`, or a distribution URL for older files.
function servesRouter(api: { domain?: string; url?: string; via?: string } | undefined, domain: string): boolean {
  if (!api?.domain || normalizeHostname(api.domain) !== domain) return false;
  if (api.via === "cloudfront") return true;
  try {
    return !!api.url && /\.cloudfront\.net$/i.test(new URL(api.url).hostname);
  } catch {
    return false;
  }
}

function findUp(dir: string, relativeFile: string): string | undefined {
  for (let current = path.resolve(dir); ; current = path.dirname(current)) {
    const candidate = path.join(current, relativeFile);
    if (fs.existsSync(candidate)) return candidate;
    if (fs.existsSync(path.join(current, "package.json")) || path.dirname(current) === current) return undefined;
  }
}

