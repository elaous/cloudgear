import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { DEFAULT_ENDPOINTS_FILE, type Endpoints, type EndpointsFile } from "./router";

const PROJECT_MARKERS = ["package.json", "go.mod", "pyproject.toml"];

export function readEndpoints(provider: string, file?: string): Endpoints | null {
  if (process.env.CLOUDGEAR_ENDPOINTS) {
    const routes = JSON.parse(process.env.CLOUDGEAR_ENDPOINTS);
    return Object.keys(routes).length ? { routes } : null;
  }
  const resolved = file ?? process.env.CLOUDGEAR_ENDPOINTS_FILE ?? findUp(process.cwd(), DEFAULT_ENDPOINTS_FILE, PROJECT_MARKERS);
  if (!resolved || !fs.existsSync(resolved)) return null;
  const parsed = JSON.parse(fs.readFileSync(resolved, "utf8")) as EndpointsFile;
  if (parsed.provider !== provider) {
    throw new Error(`${resolved} was deployed for provider "${parsed.provider}", router uses "${provider}"`);
  }
  if (!parsed.routes || Object.keys(parsed.routes).length === 0) return null;
  const apiDomain = typeof parsed.api?.domain === "string" ? parsed.api.domain : undefined;
  const apiUrl = typeof parsed.api?.url === "string" ? parsed.api.url : undefined;
  return { routes: parsed.routes, auth: parsed.auth, ...(apiDomain ? { api: { domain: apiDomain, ...(apiUrl ? { url: apiUrl } : {}), ...(parsed.api?.via === "cloudfront" ? { via: "cloudfront" as const } : {}) } } : {}) };
}

// Stops at the nearest project marker; parent endpoints are not used.
function findUp(dir: string, relativeFile: string, markers: string[] = ["package.json"]): string | undefined {
  for (let current = path.resolve(dir); ; current = path.dirname(current)) {
    const candidate = path.join(current, relativeFile);
    if (fs.existsSync(candidate)) return candidate;
    if (markers.some((marker) => fs.existsSync(path.join(current, marker))) || path.dirname(current) === current) return undefined;
  }
}

const THIS_FILE = fileURLToPath(import.meta.url);
const STACK_FILE = /(?:\(|\bat\s+)((?:file:\/\/)?\/.+?):\d+:\d+\)?\s*$/;

// "./x" is file-relative; "/x" and "x" are project-root-relative.
export function scriptPath(script: string): string {
  const frames = (new Error().stack ?? "").split("\n").slice(1);
  for (const frame of frames) {
    const found = STACK_FILE.exec(frame)?.[1];
    const file = found?.startsWith("file://") ? fileURLToPath(found) : found;
    if (!file || file === THIS_FILE) continue;
    if (script.startsWith("./") || script.startsWith("../")) return path.resolve(path.dirname(file), script);
    const manifest = findUp(path.dirname(file), "package.json");
    const root = manifest ? path.dirname(manifest) : path.dirname(file);
    const resolved = path.join(root, script.replace(/^\/+/, ""));
    const fromRoot = path.relative(root, resolved);
    if (fromRoot === ".." || fromRoot.startsWith(`..${path.sep}`)) throw new Error(`Route script "${script}" leaves the project`);
    return resolved;
  }
  throw new Error(`Cannot tell which file called url() for the script "${script}"; pass a function instead`);
}

