import { createHandler as createCoreHandler, type FunctionUrlEvent, type HandlerOptions } from "./aws";
import type { Handler, RouteSpec } from "../http";
import { logFailure } from "../log";

export interface GcpRequest {
  method: string;
  url?: string;
  originalUrl?: string;
  headers: Record<string, string | string[] | undefined>;
  rawBody?: Uint8Array;
  body?: unknown;
}

export interface GcpResponse {
  status(code: number): unknown;
  set(name: string, value: string | string[]): unknown;
  send(body: string | Uint8Array): unknown;
}

// Request context is never trusted: nothing authenticates callers first.
export function createHandler(fn: Handler, routes: RouteSpec[], options: HandlerOptions = {}) {
  const core = createCoreHandler(fn, routes, { ...options, trustContext: false });

  return async (req: GcpRequest, res: GcpResponse): Promise<void> => {
    let result: Awaited<ReturnType<typeof core>>;
    try {
      result = await core(toFunctionUrlEvent(req));
    } catch (err) {
      logFailure("CG-002", err);
      result = { statusCode: 500, headers: { "content-type": "application/json" }, body: JSON.stringify({ error: "Internal Server Error" }) };
    }
    try {
      if (!writable(result)) throw new Error("Response header or cookie holds a control character");
      res.status(result.statusCode);
      for (const [name, value] of Object.entries(result.headers)) res.set(name, value);
      if (result.cookies?.length) res.set("set-cookie", result.cookies);
      res.send(result.isBase64Encoded ? Buffer.from(result.body, "base64") : result.body);
    } catch (err) {
      logFailure("CG-002", err);
      try {
        res.status(500);
        res.set("content-type", "application/json");
        res.send(JSON.stringify({ error: "Internal Server Error" }));
      } catch (failure) {
        logFailure("CG-002", failure);
      }
    }
  };
}

function writable(result: { headers: Record<string, string>; cookies?: string[] }): boolean {
  const unsafe = /[\r\n]/;
  return !Object.entries(result.headers).some(([name, value]) => unsafe.test(name) || unsafe.test(value)) && !(result.cookies ?? []).some((cookie) => unsafe.test(cookie));
}

export function toFunctionUrlEvent(req: GcpRequest): FunctionUrlEvent {
  const [rawPath = "/", ...query] = (req.originalUrl ?? req.url ?? "/").split("?");
  const headers = Object.fromEntries(
    Object.entries(req.headers).map(([name, value]) => [name, Array.isArray(value) ? value.join(name.toLowerCase() === "cookie" ? "; " : ", ") : value]),
  );
  const binary = req.rawBody !== undefined && !isUtf8(req.rawBody);
  return {
    rawPath: rawPath || "/",
    rawQueryString: query.join("?"),
    headers,
    body: binary ? Buffer.from(req.rawBody!).toString("base64") : bodyText(req, headers),
    ...(binary ? { isBase64Encoded: true } : {}),
    requestContext: { http: { method: req.method } },
  };
}

function isUtf8(bytes: Uint8Array): boolean {
  try {
    new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    return true;
  } catch {
    return false;
  }
}

// Uses raw bytes; parsed bodies re-encode by content type.
function bodyText(req: GcpRequest, headers: Record<string, string | undefined>): string {
  if (req.rawBody) return Buffer.from(req.rawBody).toString("utf8");
  if (typeof req.body === "string") return req.body;
  if (req.body === undefined || req.body === null || typeof req.body !== "object") return "";
  if (/^application\/x-www-form-urlencoded/i.test(headers["content-type"] ?? "")) {
    return new URLSearchParams(Object.entries(req.body).map(([key, value]): [string, string] => [key, String(value)])).toString();
  }
  return Array.isArray(req.body) || Object.keys(req.body).length ? JSON.stringify(req.body) : "";
}
