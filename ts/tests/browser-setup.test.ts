import { createHash } from "node:crypto";
import path from "node:path";
import vm from "node:vm";
import { expect, test } from "bun:test";

test("a bundled setup.ts runs in a browser without process and calls the API", async () => {
  const entry = path.join(import.meta.dir, "fixtures-browser/setup.ts");
  const built = await Bun.build({ entrypoints: [entry], target: "browser", format: "esm", throw: false });
  expect(built.success).toBe(true);
  const code = (await built.outputs[0]!.text()).replace(/export\s*\{([^}]*)\};?\s*$/m, (_, names: string) => `globalThis.__exports = { ${names.replace(/(\w+)\s+as\s+(\w+)/g, "$2: $1")} };`);

  const calls: { url: string; headers: Headers }[] = [];
  const context = vm.createContext({
    location: { origin: "https://site.example" },
    crypto: globalThis.crypto,
    AbortController,
    setTimeout,
    clearTimeout,
    TextEncoder,
    URL,
    URLSearchParams,
    Headers,
    Request,
    Response,
    console,
    fetch: async (url: string, init: RequestInit = {}) => {
      calls.push({ url: String(url), headers: new Headers(init.headers) });
      return new Response("ok");
    },
  });
  vm.runInContext(code, context);
  const { $api } = (context as { __exports: { $api: () => Promise<any> } }).__exports;

  const api = await $api();
  expect(api.resolver.name).toBe("pnm");
  const body = JSON.stringify({ a: 1 });
  await api.fetch(api.resolver.urlFor({ path: "/api/products", query: { x: 1 } }), { method: "POST", body });
  expect(calls[0]!.url).toBe("https://site.example/api/products?x=1");
  expect(calls[0]!.headers.get("x-amz-content-sha256")).toBe(createHash("sha256").update(body).digest("hex"));
});
