export interface CdnClientOptions {
  // Origin to call; defaults to the page's own origin.
  base?: string;
  fetch?: typeof fetch;
}

export interface CdnClient {
  fetch(path: string, init?: RequestInit): Promise<Response>;
}

const pageOrigin = (): string | undefined => (globalThis as { location?: { origin?: string } }).location?.origin;

const WRITES = new Set(["POST", "PUT", "PATCH"]);

async function bodyBytes(body: RequestInit["body"]): Promise<Uint8Array> {
  if (body === undefined || body === null) return new Uint8Array();
  if (typeof body === "string") return new TextEncoder().encode(body);
  if (body instanceof URLSearchParams) return new TextEncoder().encode(body.toString());
  if (body instanceof ArrayBuffer) return new Uint8Array(body);
  if (ArrayBuffer.isView(body)) return new Uint8Array(body.buffer, body.byteOffset, body.byteLength);
  if (typeof Blob !== "undefined" && body instanceof Blob) return new Uint8Array(await body.arrayBuffer());
  throw new TypeError("The CDN client signs string, bytes, Blob and URLSearchParams bodies only");
}

async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new Uint8Array(bytes));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// Browser-safe: no node imports, so a bundler can ship it.
export function cdnClient(options: CdnClientOptions = {}): CdnClient {
  const send = options.fetch ?? globalThis.fetch.bind(globalThis);
  return {
    async fetch(path, init = {}) {
      if (!path.startsWith("/") || path.startsWith("//") || path.startsWith("/\\")) {
        throw new Error(`fetch takes a path starting with "/", got "${path}"; the client owns the host`);
      }
      let base = options.base ?? pageOrigin() ?? "";
      while (base.endsWith("/")) base = base.slice(0, -1);
      if (!base) throw new Error("No base: pass { base } outside a browser");
      const method = (init.method ?? "GET").toUpperCase();
      const headers = new Headers(init.headers);
      if ((WRITES.has(method) || (init.body !== undefined && init.body !== null)) && !headers.has("x-amz-content-sha256")) {
        headers.set("x-amz-content-sha256", await sha256Hex(await bodyBytes(init.body)));
      }
      return send(`${base}${path}`, { ...init, method, headers });
    },
  };
}
