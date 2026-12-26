import { assertTimeoutMs, debug, errorSummary, fetchWithHeaderTimeout, timed } from "@cloudgear/debug";
import {
  INVOKE_CONTENT_TYPE,
  ROUTE_HEADER,
  PARAM,
  ANY_METHOD,
  allowHeader,
  assertMethod,
  assertRouteMethod,
  buildInput,
  compilePath,
  invoke,
  matchPath,
  parseBody,
  type response,
  routeKey,
  serializeRequest,
  vercelRequestFrom,
  type Handler,
  type HttpResult,
  type OriginalRequest,
  type ResponseKind,
  type RequestContext,
  type Method,
  type RouteMethod,
  type PathParams,
  type Provider,
} from "./http";
import type { Authenticator } from "./auth";
import { logFailure } from "./log";
import { VercelResponse } from "./vercel";
import type { ScheduleSpec } from "./cron";
import { readEndpoints, scriptPath } from "./node";
import { signFunctionUrlRequest, type AwsCredentialsProvider } from "./sign";

export type ProviderOptions = Record<string, string | number | boolean>;

export type Authentication = "iam" | "none";
export type EndpointAuth = Authentication;

// Shape-typed values from @cloudgear/secrets and @cloudgear/events.
export type EnvOption = { readonly kind: "env"; readonly prefix: string; readonly names: object } | { readonly prefix: string; readonly all: true };
export type EventOption = { readonly kind: "event"; readonly type: string };
export type PolicyOption = { readonly kind: "policy"; readonly name: string };

export interface RouteOptions {
  name?: string;
  public?: boolean;
  // "none" leaves the function URL unsigned so webhooks reach it through a CDN; aws only, literal.
  authenticated?: "none";
  // Literals only; read by generate.
  options?: ProviderOptions;
  // Project-root paths, packaged with the function; literals only.
  include?: string | string[];
  request?: boolean;
  // Second argument: `response` helper or `VercelResponse` writer.
  response?: typeof response | typeof VercelResponse;
  schedule?: ScheduleSpec | ScheduleSpec[];
  on?: EventOption | EventOption[];
  // Secrets for the environment; read inline only.
  env?: EnvOption | EnvOption[];
  // Inline IAM policies put on the function's role (see @cloudgear/iam): `policies: [readBucket]`.
  policies?: PolicyOption | PolicyOption[];
}

export type FetchBody = string | Uint8Array | ArrayBuffer | URLSearchParams | Record<string, unknown> | unknown[];

export interface FetchOpts {
  // Defaults to the route's own method, GET for a "*" route.
  method?: Method | Lowercase<Method>;
  headers?: Record<string, string> | Headers;
  // Objects and arrays are sent as JSON.
  body?: FetchBody;
  query?: Record<string, string | number | boolean> | URLSearchParams | string;
  // Fills {placeholders} in the route's path; "." and ".." are refused.
  params?: Record<string, string | number>;
  // Replaces the router's timeout signal.
  signal?: AbortSignal;
}

export interface InvokeOpts {
  // Deployed functions drop it unless they trust the router.
  context?: RequestContext;
  // Sent to a deployed function, such as its token header.
  headers?: Record<string, string>;
  // Replaces the router's timeout signal.
  signal?: AbortSignal;
}

export interface RouteRef {
  // Skips the HTTP route, rateLimit and authenticate.
  invoke(input?: object, opts?: InvokeOpts): Promise<Response>;
}

interface PeerSource {
  requestIP?(req: Request): { address: string } | null | undefined;
}

export interface RouterFetch {
  // Bun.serve passes its server; its requestIP is the rate limit key when X-Forwarded-For has no usable entry.
  (req: Request, server?: unknown): Promise<Response>;
  (input: string | URL, init?: RequestInit): Promise<Response>;
  (name: string, opts?: FetchOpts): Promise<Response>;
}

export interface EndpointsFile {
  provider: string;
  routes: Record<string, string>;
  auth?: EndpointAuth;
  cdn?: { domain: string; url: string; id?: string };
  cdns?: Record<string, { domain: string; url: string; id?: string }>;
  api?: { domain: string; url: string; id?: string; via?: "cloudfront" };
}

export interface RateLimit {
  limit: number;
  windowMs: number;
  // Required unless `trustProxy` is set.
  key?: (req: Request) => string;
  // Enable only behind a proxy that overwrites X-Forwarded-For.
  trustProxy?: boolean;
  // Nth X-Forwarded-For entry from the right; implies trustProxy.
  // A missing or empty entry falls back to the socket peer address, else one shared "unknown" key.
  trustedHops?: number;
}

export interface FunctionRouterOptions {
  mode?: "local" | "remote";
  endpoints?: Record<string, string>;
  endpointsFile?: string;
  // Literal only: generate reads it; defaults to "iam".
  authenticated?: Authentication;
  credentials?: AwsCredentialsProvider;
  // Literal only: generate reads it; defaults to --region or AWS_REGION.
  region?: string;
  // GCP only: the project the functions deploy to; defaults to GOOGLE_CLOUD_PROJECT or the credentials' project.
  project?: string;
  // Return null for 401; `public` routes skip it.
  authenticate?: Authenticator;
  // Also serves Cert's domain routes via API Gateway; skips `authenticate`.
  cert?: { readonly domain: string };
  // Literals only; read by generate.
  functionOptions?: ProviderOptions;
  // Runs every function inside an existing VPC (see @cloudgear/network); read by generate.
  network?: { readonly provider: string };
  // Tolerated unset variables; literal names, not required by generate.
  optionalEnv?: string[];
  env?: EnvOption | EnvOption[];
  // Policies every function gets (see RouteOptions.policies).
  policies?: PolicyOption | PolicyOption[];
  // Per-process; serverless instances do not share counters.
  rateLimit?: RateLimit;
  // Milliseconds to wait for connect and response headers of each call; a positive integer, default 60000. The body read is not bounded.
  timeoutMs?: number;
}

interface CompiledRoute {
  method: RouteMethod;
  path: string;
  key: string;
  name: string;
  public: boolean;
  matcher: ReturnType<typeof compilePath>;
  fn?: (...args: any[]) => unknown;
  request: boolean;
  response?: ResponseKind;
  script?: string;
}

export interface Endpoints {
  routes: Record<string, string>;
  auth?: EndpointAuth;
  api?: { domain: string; url?: string; via?: "cloudfront" };
}

type Target = { kind: "local" | "api" | "cdn" | "function"; base: string };

const SCHEME_URL = /^[a-z][a-z\d+.-]*:\/\//i;
const ABSOLUTE_INPUT = /^(?:[a-z][a-z\d+.-]*:\/\/|\/\/|\\\\)/i;
const CLOUDFRONT_HOST = /\.cloudfront\.net$/i;
export const DEFAULT_ENDPOINTS_FILE = ".cloudgear/endpoints.json";
const PLACEHOLDER_ORIGIN = "http://router.invalid";

// Oldest counters dropped past this to bound memory.
const MAX_TRACKED_CLIENTS = 10_000;
export const MAX_BODY_BYTES = 6 * 1024 * 1024;

export class FunctionRouter {
  private readonly routes: CompiledRoute[] = [];
  private readonly windows = new Map<string, { start: number; count: number }>();
  private endpoints: Endpoints | null | undefined;
  private server: { url: URL; stop(force?: boolean): void } | undefined;

  constructor(
    readonly provider: Provider,
    private readonly options: FunctionRouterOptions = {},
  ) {
    const limit = options.rateLimit;
    if (limit && !limit.key && !limit.trustProxy && limit.trustedHops === undefined) {
      throw new Error("rateLimit needs a key(req) function, or trustProxy: true to use X-Forwarded-For");
    }
    if (limit?.trustedHops !== undefined && !(Number.isInteger(limit.trustedHops) && limit.trustedHops >= 1)) {
      throw new Error("rateLimit trustedHops must be a positive integer");
    }
    if (limit && (!(limit.limit >= 1) || !(limit.windowMs > 0))) throw new Error("rateLimit needs a positive limit and windowMs");
    assertTimeoutMs(options.timeoutMs);
  }

  url<P extends string>(method: RouteMethod | Lowercase<Method>, path: P, script: string, options?: RouteOptions): this;
  url<P extends string>(
    method: RouteMethod | Lowercase<Method>,
    path: P,
    fn: (...args: any[]) => unknown,
    options: RouteOptions & ({ request: true } | { response: typeof response | typeof VercelResponse }),
  ): this;
  url<P extends string, I extends { readonly [K in PathParams<P>]: unknown }, O>(
    method: RouteMethod | Lowercase<Method>,
    path: P,
    fn: Handler<I, O>,
    options?: RouteOptions,
  ): this;
  url(method: RouteMethod | Lowercase<Method>, path: string, handler: ForeignHandler, options?: Omit<RouteOptions, "request" | "response" | "include">): this;
  url(name: string): RouteRef;
  url(first: string, ...rest: [path?: string, handler?: ((...args: any[]) => unknown) | string | ForeignHandler, options?: RouteOptions]): this | RouteRef {
    if (!rest.length) return { invoke: (input, opts) => this.invokeRoute(first, input, opts) };
    const [path, handler, options = {}] = rest as [string, ((...args: any[]) => unknown) | string | ForeignHandler, RouteOptions?];
    const method = first as RouteMethod | Lowercase<Method>;
    if (typeof handler === "object") return this.foreignUrl(method, path, handler, options);
    const route = { method: assertRouteMethod(method), path };
    const key = routeKey(route);
    if (this.routes.some((r) => r.key === key)) throw new Error(`Route "${key}" is already registered`);
    const script = typeof handler === "string" ? scriptPath(handler) : undefined;
    const fn = typeof handler === "function" ? handler : undefined;
    const name = options.name ?? (fn?.name || key);
    if (!name) throw new Error(`Route "${key}": name must not be empty`);
    if (name.startsWith("/") || name.startsWith("\\") || SCHEME_URL.test(name)) {
      throw new Error(`Route "${key}": name "${name}" must not start with "/" or "\\" or look like a URL; fetch would read it as a path`);
    }
    if (this.routes.some((r) => r.name === name)) {
      throw new Error(`Route name "${name}" is already used; pass { name } to tell routes apart`);
    }
    this.routes.push({ ...route, key, name, public: options.public ?? false, matcher: compilePath(path), fn, script, request: options.request === true, response: options.response === VercelResponse ? "writer" : options.response ? "helper" : undefined });
    return this;
  }

  private foreignUrl(method: RouteMethod | Lowercase<Method>, path: string, handler: ForeignHandler, options: RouteOptions): this {
    if (typeof handler.zip !== "string" || !handler.zip) throw new Error(`Route "${method} ${path}": a foreign handler needs a zip`);
    const name = options.name;
    const run = Object.defineProperty(
      () => {
        throw new Error(`The foreign handler "${handler.zip}" runs only when deployed`);
      },
      "name",
      { value: name ?? "" },
    );
    return this.url(method, path, run, name ? { ...options, name } : options);
  }

  get mode(): "local" | "remote" {
    if (this.options.mode) return this.options.mode;
    return this.loadEndpoints() ? "remote" : "local";
  }

  fetch: RouterFetch = ((target: Request | string | URL, second?: FetchOpts | RequestInit | PeerSource) => {
    if (target instanceof Request) return this.handle(target, second as PeerSource | undefined);
    return this.fetchClient(target, second as FetchOpts | RequestInit | undefined);
  }) as RouterFetch;

  fetchVia(base: string, input: string, init?: FetchOpts | RequestInit): Promise<Response> {
    return this.fetchClient(input, init, trimTrailingSlashes(base));
  }

  private fetchClient(target: string | URL, second: FetchOpts | RequestInit | undefined, cdnBase?: string): Promise<Response> {
    if (target instanceof URL || (typeof target === "string" && (target.startsWith("/") || target.startsWith("\\") || SCHEME_URL.test(target)))) {
      return this.fetchPath(target, second as RequestInit | undefined, cdnBase);
    }
    if (typeof target === "string") return this.fetchRoute(target, second as FetchOpts | undefined, cdnBase);
    throw new TypeError("fetch takes a Request, a path or a route name");
  }

  urlFrom(name: string, params: Record<string, string | number> = {}): URL {
    return this.routeUrl(name, params);
  }

  private routeUrl(name: string, params: Record<string, string | number>, cdnBase?: string): URL {
    const route = this.routes.find((r) => r.name === name);
    if (!route) throw new Error(`No route named "${name}"; known routes: ${this.routes.map((r) => r.name).join(", ") || "none"}`);
    const template = cdnBase === undefined ? this.urls()[name] : `${cdnBase}${route.path}`;
    if (!template) throw new Error(`Route "${name}" has no URL yet; deploy it or call listen() first`);
    const unused = new Set(Object.keys(params));
    const filled = template.replace(new RegExp(PARAM.source, "g"), (_, key: string) => {
      if (!(key in params)) throw new Error(`Route "${name}" needs the path parameter "${key}"`);
      unused.delete(key);
      const value = String(params[key]);
      if (value === "." || value === "..") throw new Error(`Path parameter "${key}" of route "${name}" cannot be "${value}"`);
      return encodeURIComponent(value);
    });
    if (unused.size) throw new Error(`Route "${name}" has no path parameter ${[...unused].map((k) => `"${k}"`).join(", ")}`);
    return new URL(filled);
  }

  private async invokeRoute(name: string, input: object = {}, opts: InvokeOpts = {}): Promise<Response> {
    const route = this.routes.find((r) => r.name === name);
    if (!route) throw new Error(`CG-004 cloudgear: no route named "${name}"; known routes: ${this.routes.map((r) => r.name).join(", ") || "none"}`);
    const { input: payload, context } = jsonEnvelope(name, input, opts.context ?? {});
    if (route.request) throw new Error(`CG-006 cloudgear: "${name}" takes a request, not an input; call it with router.fetch(path, init)`);
    debug("router", `invoke ${route.key} in ${this.mode} mode`, () => ({ inputKeys: Object.keys(payload) }));

    if (this.mode === "local") {
      if (!this.options.mode && globalThis.process?.env.AWS_LAMBDA_FUNCTION_NAME) {
        throw new Error(`CG-007 cloudgear: no deployed endpoints to invoke "${name}" from inside a function; pass endpoints to the router, or mode: "local" to run it in this process`);
      }
      if (opts.signal?.aborted) throw invokeFailed(name, opts.signal.reason);
      const { fn, error } = await this.handlerOf(route);
      if (!fn) throw new Error(`CG-008 cloudgear: cannot invoke "${name}": ${error}`);
      return toResponse(await timed("router", `local invoke ${route.key}`, () => invoke(fn, payload, context, { response: route.response })));
    }

    const url = this.loadEndpoints()?.routes[route.key];
    if (!url) throw new Error(`CG-009 cloudgear: no deployed endpoint for "${name}" (${route.key}); run cloudgear apply`);
    const signed = this.authMode(this.loadEndpoints()) === "iam";
    const headers = callerHeaders(name, opts.headers, signed);
    try {
      return relay(
        await request(url, payload, {
          route: route.key,
          context,
          headers,
          sign: signed ? { credentials: this.options.credentials, region: this.options.region } : undefined,
          signal: opts.signal,
          timeoutMs: this.options.timeoutMs,
        }),
      );
    } catch (err) {
      throw invokeFailed(name, err);
    }
  }

  private async fetchRoute(name: string, opts: FetchOpts = {}, cdnBase?: string): Promise<Response> {
    const url = this.routeUrl(name, opts.params ?? {}, cdnBase);
    const routeMethod = this.routes.find((r) => r.name === name)!.method;
    const method = assertMethod((opts.method ?? (routeMethod === ANY_METHOD ? "GET" : routeMethod)).toUpperCase());
    if (opts.query !== undefined) {
      const query = opts.query instanceof URLSearchParams || typeof opts.query === "string" ? new URLSearchParams(opts.query) : new URLSearchParams(Object.entries(opts.query).map(([k, v]): [string, string] => [k, String(v)]));
      for (const [key, value] of query) url.searchParams.append(key, value);
    }
    const headers = new Headers(opts.headers);
    let body: Uint8Array | string | undefined;
    if (opts.body !== undefined) {
      if (method === "GET" || method === "HEAD") throw new Error(`A ${method} request cannot have a body`);
      const given = opts.body;
      if (typeof given === "string") body = given;
      else if (given instanceof Uint8Array) body = given;
      else if (given instanceof ArrayBuffer) body = new Uint8Array(given);
      else if (given instanceof URLSearchParams) {
        body = given.toString();
        if (!headers.has("content-type")) headers.set("content-type", "application/x-www-form-urlencoded");
      } else if (Array.isArray(given) || Object.getPrototypeOf(given) === Object.prototype || Object.getPrototypeOf(given) === null) {
        body = JSON.stringify(given);
        if (!headers.has("content-type")) headers.set("content-type", "application/json");
      } else {
        throw new TypeError("fetch body must be a string, bytes, URLSearchParams, a plain object or an array");
      }
    }
    // CloudFront origin access control needs the payload hash on writes.
    if (cdnBase !== undefined) await addCdnDigest(headers, method, body ?? new Uint8Array());
    else if (method === "POST" || method === "PUT" || method === "PATCH") {
      headers.set("x-amz-content-sha256", await sha256Hex(body ?? ""));
    }
    debug("router", `fetch ${method} ${name}`);
    return fetchWithHeaderTimeout(url, { signal: opts.signal, method, headers, body: body as RequestInit["body"], redirect: "manual" }, this.options.timeoutMs);
  }

  private async fetchPath(input: string | URL, init: RequestInit = {}, cdnBase?: string): Promise<Response> {
    const parsed = this.parseClientPath(input);
    const { route, method } = this.pickRoute(parsed.pathname, init.method);
    const target: Target | undefined = cdnBase === undefined ? this.resolver()(route) : { kind: "cdn", base: cdnBase };
    if (!target) throw new Error(`Route "${route.name}" has no URL yet; deploy it or call listen() first`);
    if ((method === "GET" || method === "HEAD") && init.body !== undefined && init.body !== null) throw new Error(`A ${method} request cannot have a body`);
    const original = new Request(`${PLACEHOLDER_ORIGIN}${parsed.pathname}${parsed.search}`, { ...init, method });
    debug("router", `fetch ${method} ${route.key} via ${target.kind}`);
    if (target.kind === "function") return this.fetchFunctionUrl(route, this.loadEndpoints()!.routes[route.key]!, parsed, original, init);
    const headers = new Headers(original.headers);
    const bytes = new Uint8Array(await original.arrayBuffer());
    const hasBody = bytes.length > 0 || method === "POST" || method === "PUT" || method === "PATCH";
    if (target.kind === "cdn") await addCdnDigest(headers, method, bytes);
    return fetchWithHeaderTimeout(`${target.base}${parsed.pathname}${parsed.search}`, { ...init, method, headers, body: hasBody ? bytes : undefined, redirect: "manual" }, this.options.timeoutMs);
  }

  private parseClientPath(input: string | URL): URL {
    if (input instanceof URL) {
      if (input.protocol !== "http:" && input.protocol !== "https:") throw new Error(`fetch takes a path, got a ${input.protocol} URL "${input.href}"`);
      if (input.host) throw new Error(`fetch takes a path and query without a host, got "${input.href}"; the router owns the host`);
      return new URL(`${input.pathname}${input.search}`, PLACEHOLDER_ORIGIN);
    }
    if (ABSOLUTE_INPUT.test(input)) throw new Error(`fetch takes a path and query without a host, got "${input}"; the router owns the host`);
    const parsed = new URL(input, PLACEHOLDER_ORIGIN);
    if (parsed.origin !== PLACEHOLDER_ORIGIN) throw new Error(`fetch takes a path and query without a host, got "${input}"; the router owns the host`);
    return parsed;
  }

  private pickRoute(pathname: string, requested: string | undefined): { route: CompiledRoute; method: Method } {
    const matches: CompiledRoute[] = [];
    for (const route of this.routes) {
      let params: Record<string, string> | null;
      try {
        params = matchPath(route.matcher, pathname);
      } catch {
        throw new Error(`Malformed path "${pathname}"`);
      }
      if (params) matches.push(route);
    }
    if (!matches.length) throw new Error(`No route matches "${pathname}"`);
    const methods = [...new Set(matches.map((r) => r.method))];
    if (requested === undefined) {
      const defaults = [...new Set(methods.map((m) => (m === ANY_METHOD ? "GET" : m)))];
      if (defaults.length > 1) throw new Error(`"${pathname}" matches routes for ${methods.join(", ")}; pass init.method`);
      const method = defaults[0] as Method;
      return { route: matches.find((r) => this.acceptsMethod(r, method))!, method };
    }
    const method = assertMethod(requested.toUpperCase());
    const route = matches.find((r) => this.acceptsMethod(r, method));
    if (!route) throw new Error(`Method ${method} is not allowed for "${pathname}"; allowed: ${methods.join(", ")}`);
    return { route, method };
  }

  private async fetchFunctionUrl(route: CompiledRoute, url: string, parsed: URL, original: Request, init: RequestInit): Promise<Response> {
    const unsupported = Object.keys(init).filter((key) => !["method", "headers", "body"].includes(key) && (init as Record<string, unknown>)[key] !== undefined);
    if (unsupported.length) throw new Error(`fetch to a function URL does not support init.${unsupported.join(", init.")}`);
    const forwarded = original.clone() as Request;
    let input: Record<string, unknown>;
    try {
      const params = matchPath(route.matcher, parsed.pathname)!;
      input = buildInput(parseBody(await original.text(), original.headers.get("content-type")), parsed.searchParams, params);
    } catch {
      throw new Error("Malformed request body");
    }
    return this.callFunction(route, url, input, {}, forwarded.headers, route.request ? forwarded : undefined);
  }

  private handle = async (received: Request, server?: PeerSource): Promise<Response> => {
    const url = new URL(received.url);
    debug("router", `${received.method} request`);
    let bounded: Request | null;
    try {
      bounded = await boundedRequest(received);
    } catch {
      return Response.json({ error: "Malformed request body" }, { status: 400 });
    }
    if (!bounded) return Response.json({ error: "Payload too large" }, { status: 413 });
    const req = bounded;
    const limited = this.checkRateLimit(req, server);
    if (limited) {
      debug("router", `rate limited ${req.method}`);
      return limited;
    }

    const served = await this.serve(req, url, req.method);
    return served ?? (req.method === "HEAD" ? await this.serve(req, url, "GET", true) : null) ?? this.notFound(url, req.method);
  };

  // Null when no route accepts the method.
  private async serve(req: Request, url: URL, method: string, headFallback = false): Promise<Response | null> {
    for (const route of this.routes) {
      let params: Record<string, string> | null;
      try {
        params = matchPath(route.matcher, url.pathname);
      } catch {
        return Response.json({ error: "Malformed path" }, { status: 400 });
      }
      if (!params) continue;
      if (!this.acceptsMethod(route, method)) continue;
      debug("router", `matched ${route.key}`, { name: route.name, public: route.public, params: Object.keys(params) });
      let context: RequestContext = {};
      if (this.options.authenticate && !route.public) {
        let principal: Awaited<ReturnType<Authenticator>>;
        try {
          principal = await this.options.authenticate(req);
        } catch (err) {
          logFailure("CG-001", err);
          debug("router", `authentication failed: ${errorSummary(err)}`);
          return Response.json({ error: "Authentication unavailable" }, { status: 503 });
        }
        if (!principal) {
          debug("router", `rejected ${route.key}: no valid principal`);
          return Response.json({ error: "Unauthorized" }, { status: 401, headers: { "www-authenticate": "Bearer" } });
        }
        debug("router", `authenticated ${route.key}`);
        context = { auth: principal };
      }
      const original = route.request ? (req.clone() as Request) : undefined;
      let input: Record<string, unknown>;
      try {
        input = buildInput(parseBody(await req.text(), req.headers.get("content-type")), url.searchParams, params);
      } catch {
        return Response.json({ error: "Malformed request body" }, { status: 400 });
      }
      const answer = await this.dispatch(route, input, context, req, original, params);
      return headFallback || (req.method === "HEAD" && route.method !== "HEAD") ? new Response(null, { status: answer.status, headers: answer.headers }) : answer;
    }
    return null;
  }

  private notFound(url: URL, method: string): Response {
    let allow: string | undefined;
    try {
      allow = allowHeader(this.routes, url.pathname);
    } catch {
      return Response.json({ error: "Malformed path" }, { status: 400 });
    }
    debug("router", allow ? `method not allowed for ${method}` : `no route for ${method} ${url.pathname}`);
    if (!allow) return Response.json({ error: "Not found" }, { status: 404 });
    return Response.json({ error: "Not found" }, { status: 405, headers: { allow } });
  }

  private acceptsMethod(route: CompiledRoute, method: string): boolean {
    if (route.method === method) return true;
    if (route.method !== ANY_METHOD) return false;
    return !this.routes.some((other) => other.method === method && other.matcher.regex.source === route.matcher.regex.source);
  }

  listen(port: number = Number(globalThis.process?.env.PORT ?? 3000)): Record<string, string> {
    // Importing the router in Lambda does not serve.
    if (globalThis.process?.env.AWS_LAMBDA_FUNCTION_NAME) return {};
    if (this.mode === "remote" && !this.loadEndpoints()) {
      throw new Error("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints");
    }
    const bun = (globalThis as unknown as { Bun: { serve(options: { port: number; fetch: (req: Request, server?: PeerSource) => Promise<Response> }): { url: URL; stop(force?: boolean): void } } }).Bun;
    this.server = bun.serve({ port, fetch: this.handle });
    console.log(`cloudgear: ${this.routes.length} route(s) on ${this.server.url} (${this.mode})`);
    return this.urls();
  }

  stop(): void {
    this.server?.stop(true);
    this.server = undefined;
  }

  // Path params stay as {placeholders}; remote mode uses deployed URL.
  urls(): Record<string, string> {
    const resolve = this.resolver();
    const urls: Record<string, string> = {};
    for (const route of this.routes) {
      const target = resolve(route);
      if (target) urls[route.name] = `${target.base}${route.path}`;
    }
    return urls;
  }

  private resolver(): (route: CompiledRoute) => Target | undefined {
    const remote = this.mode === "remote";
    const endpoints = remote ? this.loadEndpoints() : null;
    if (remote && !endpoints) throw new Error("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints");
    const local = this.server?.url.origin;
    const apiDomain = remote ? (this.options.cert?.domain ?? endpoints?.api?.domain) : undefined;
    if (apiDomain) {
      const kind = !this.options.cert && servedByCdn(endpoints?.api) ? "cdn" : "api";
      return () => ({ kind, base: `https://${apiDomain}` });
    }
    if (!endpoints && !local) throw new Error("No deployed endpoints and the router is not listening; call listen() first");
    return (route) => {
      const base = endpoints ? endpoints.routes[route.key] : local;
      if (!base) return undefined;
      return { kind: endpoints ? "function" : "local", base: base.replace(/\/$/, "") };
    };
  }

  private checkRateLimit(req: Request, server?: PeerSource): Response | null {
    const limit = this.options.rateLimit;
    if (!limit) return null;
    const key = limit.key ? limit.key(req) : forwardedClient(req.headers.get("x-forwarded-for"), limit.trustedHops) || peerAddress(server, req) || "unknown";
    const now = Date.now();
    let window = this.windows.get(key);
    if (!window || now - window.start >= limit.windowMs) {
      if (!window && this.windows.size >= MAX_TRACKED_CLIENTS) {
        this.windows.delete(this.windows.keys().next().value!);
      }
      this.windows.delete(key);
      window = { start: now, count: 0 };
      this.windows.set(key, window);
    }
    if (++window.count <= limit.limit) return null;
    const retryAfter = Math.max(1, Math.ceil((window.start + limit.windowMs - now) / 1000));
    return Response.json({ error: "Too many requests" }, { status: 429, headers: { "retry-after": String(retryAfter) } });
  }

  private async handlerOf(route: CompiledRoute): Promise<{ fn?: (...args: any[]) => unknown; error?: string }> {
    if (route.fn) return { fn: route.fn };
    let loaded: unknown;
    try {
      loaded = (await import(route.script!)).default;
    } catch (err) {
      console.error(err);
      return { error: "Route script failed to load" };
    }
    if (typeof loaded !== "function") return { error: "Route script has no default export function" };
    route.fn = loaded as (...args: any[]) => unknown;
    return { fn: route.fn };
  }

  private async dispatch(route: CompiledRoute, input: Record<string, unknown>, context: RequestContext, req: Request, original?: Request, params?: Record<string, string>): Promise<Response> {
    debug("router", `dispatching ${route.key} in ${this.mode} mode`, () => ({ inputKeys: Object.keys(input) }));
    if (this.mode === "local") {
      const { fn, error } = await this.handlerOf(route);
      if (!fn) return Response.json({ error }, { status: 500 });
      const vercel = original ? vercelRequestFrom({ method: original.method, url: original.url, headers: Object.fromEntries(original.headers), raw: new Uint8Array(await original.arrayBuffer()) }, params) : undefined;
      const result = await timed("router", `local call ${route.key}`, () => invoke(fn, input, context, { request: vercel, response: route.response }));
      debug("router", `local ${route.key} -> ${result.status}`);
      return toResponse(result);
    }
    const url = this.loadEndpoints()?.routes[route.key];
    if (!url) {
      debug("router", `no deployed endpoint for ${route.key}`, { known: Object.keys(this.loadEndpoints()?.routes ?? {}) });
      return Response.json({ error: `No deployed endpoint for "${route.key}"` }, { status: 502 });
    }
    return this.callFunction(route, url, input, context, req.headers, original);
  }

  private async callFunction(route: CompiledRoute, url: string, input: Record<string, unknown>, context: RequestContext, requestHeaders: { get(name: string): string | null }, original?: Request): Promise<Response> {
    let upstream: Response;
    try {
      const header = (this.options.authenticate as { header?: string } | undefined)?.header;
      // `authorization` is taken by SigV4; use a dedicated header.
      const token = header && header !== "authorization" && !route.public ? requestHeaders.get(header) : null;
      upstream = await request(url, input, {
        route: route.key,
        context,
        original: original ? await serializeRequest(original) : undefined,
        headers: token && header ? { [header]: token } : undefined,
        sign: this.authMode(this.loadEndpoints()) === "iam" ? { credentials: this.options.credentials, region: this.options.region } : undefined,
        timeoutMs: this.options.timeoutMs,
      });
    } catch (err) {
      logFailure("CG-003", err, route.key);
      debug("router", `remote call to ${route.key} failed: ${errorSummary(err)}`);
      return Response.json({ error: "Function unreachable" }, { status: 502 });
    }
    debug("router", `remote ${route.key} -> ${upstream.status}`);
    return relay(upstream);
  }

  private authMode(endpoints: Endpoints | null): Authentication {
    return this.options.authenticated ?? endpoints?.auth ?? (this.provider === "aws" ? "iam" : "none");
  }

  private loadEndpoints(): Endpoints | null {
    if (this.endpoints !== undefined) return this.endpoints;
    this.endpoints = this.options.endpoints
      ? { routes: this.options.endpoints }
      : readEndpoints(this.provider, this.options.endpointsFile);
    return this.endpoints;
  }
}

function relay(upstream: Response): Response {
  const headers = new Headers(upstream.headers);
  // Decoded body: headers describing the raw bytes are stale.
  for (const name of ["content-encoding", "content-length", "transfer-encoding"]) headers.delete(name);
  return new Response(upstream.body, { status: upstream.status, headers });
}

// Local and deployed functions get the same JSON values.
function jsonEnvelope(name: string, input: object, context: RequestContext): { input: Record<string, unknown>; context: RequestContext } {
  const refused = `CG-005 cloudgear: input of "${name}" must be a JSON object`;
  if (input instanceof Map || input instanceof Set) throw new Error(refused);
  let envelope: { input?: unknown; context: RequestContext };
  try {
    envelope = JSON.parse(JSON.stringify({ input, context }));
  } catch (err) {
    throw new Error(`CG-005 cloudgear: input or context of "${name}" is not JSON`, { cause: err });
  }
  if (typeof envelope.input !== "object" || envelope.input === null || Array.isArray(envelope.input)) throw new Error(refused);
  return envelope as { input: Record<string, unknown>; context: RequestContext };
}

const ENVELOPE_HEADERS = new Set(["content-type", "host", ROUTE_HEADER.toLowerCase()]);

// Lower-cased so no name is signed once and sent twice.
function callerHeaders(name: string, given: Record<string, string> = {}, signed: boolean): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const [key, value] of Object.entries(given)) {
    const header = key.toLowerCase();
    if (ENVELOPE_HEADERS.has(header) || header.startsWith("x-amz-") || (signed && header === "authorization")) {
      throw new Error(`CG-011 cloudgear: invoke of "${name}" sets the "${header}" header itself`);
    }
    headers[header] = value;
  }
  return headers;
}

function invokeFailed(name: string, cause: unknown): Error {
  return new Error(`CG-010 cloudgear: invoke of "${name}" failed: ${errorSummary(cause)}`, { cause });
}

function toResponse(result: HttpResult): Response {
  const headers = new Headers(result.headers);
  for (const cookie of result.cookies ?? []) headers.append("set-cookie", cookie);
  return new Response((result.base64 ? Buffer.from(result.body, "base64") : result.body) || null, { status: result.status, headers });
}

export async function request(
  url: string,
  input: unknown,
  init: {
    route?: string;
    context?: RequestContext;
    original?: OriginalRequest;
    headers?: Record<string, string>;
    sign?: { credentials?: AwsCredentialsProvider; region?: string };
    signal?: AbortSignal;
    timeoutMs?: number;
  } = {},
): Promise<Response> {
  const body = JSON.stringify({ input, context: init.context ?? {}, ...(init.original ? { request: init.original } : {}) });
  const headers: Record<string, string> = {
    "content-type": INVOKE_CONTENT_TYPE,
    ...(init.route ? { [ROUTE_HEADER]: init.route } : {}),
    ...init.headers,
  };
  const finalHeaders = init.sign ? await signFunctionUrlRequest(url, body, headers, init.sign) : headers;
  const target = new URL(url);
  // Redirects are not followed; a stale signature would be resent.
  return timed("router", `POST ${target.host}${target.pathname}`, () => fetchWithHeaderTimeout(url, { method: "POST", headers: finalHeaders, body, redirect: "manual", signal: init.signal }, init.timeoutMs), {
    route: init.route,
    signed: !!init.sign,
    bytes: body.length,
  });
}

// Null when the body exceeds MAX_BODY_BYTES or content-length is not a number within it; a body without content-length is buffered to count it; GET and HEAD bodies are dropped.
async function boundedRequest(req: Request): Promise<Request | null> {
  const declared = req.headers.get("content-length");
  if (declared !== null) return Number(declared) <= MAX_BODY_BYTES ? req : null;
  if (!req.body) return req;
  const chunks: Uint8Array[] = [];
  let size = 0;
  const reader = req.body.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > MAX_BODY_BYTES) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  const bodyless = req.method === "GET" || req.method === "HEAD";
  return new Request(req.url, { method: req.method, headers: req.headers, body: bodyless ? undefined : Buffer.concat(chunks) });
}

function forwardedClient(header: string | null, trustedHops = 0): string {
  const entries = (header ?? "").split(",").map((entry) => entry.trim());
  const chosen = trustedHops > 0 ? entries[entries.length - trustedHops] : entries[0];
  return chosen ?? "";
}

function peerAddress(server: PeerSource | undefined, req: Request): string {
  try {
    return normalizePeer(server?.requestIP?.(req)?.address ?? "");
  } catch {
    return "";
  }
}

// Brackets, port-less host, zone ID and IPv4-mapped form are dropped; IPv6 is compressed lowercase.
function normalizePeer(address: string): string {
  let host = address.trim().replace(/^\[(.*)\]$/, "$1").replace(/%.*$/, "").toLowerCase();
  const mapped = /^(?:0{0,4}:){2,5}ffff:(\d{1,3}(?:\.\d{1,3}){3})$/.exec(host);
  if (mapped) return mapped[1]!;
  if (host.includes(":")) {
    try {
      host = new URL(`http://[${host}]`).hostname.slice(1, -1);
    } catch {
      return host;
    }
  }
  return host;
}

function trimTrailingSlashes(value: string): string {
  let end = value.length;
  while (end > 0 && value[end - 1] === "/") end--;
  return value.slice(0, end);
}

async function sha256Hex(payload: Uint8Array | string): Promise<string> {
  const bytes = typeof payload === "string" ? new TextEncoder().encode(payload) : payload;
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new Uint8Array(bytes));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function addCdnDigest(headers: Headers, method: string, payload: Uint8Array | string): Promise<void> {
  const hasBody = payload.length > 0 || method === "POST" || method === "PUT" || method === "PATCH";
  if (hasBody && !headers.has("x-amz-content-sha256")) {
    headers.set("x-amz-content-sha256", await sha256Hex(payload));
  }
}

function servedByCdn(api: Endpoints["api"]): boolean {
  if (!api) return false;
  if (api.via) return true;
  try {
    return !!api.url && CLOUDFRONT_HOST.test(new URL(api.url).hostname);
  } catch {
    return false;
  }
}

// A prebuilt handler zip; only the Go CLI reads it.
export interface ForeignHandler {
  // "./x.zip" is relative to the calling file, any other path to the project root.
  zip: string;
  // The Lambda handler; defaults to "bootstrap".
  handler?: string;
  architecture?: "x86_64" | "arm64";
  // The function's name; defaults to the zip's file name.
  name?: string;
}
