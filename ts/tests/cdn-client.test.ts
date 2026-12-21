import { createHash } from "node:crypto";
import { describe, expect, test } from "bun:test";
import { cdnClient } from "@cloudgear/cdn/client";

const sha = (data: string) => createHash("sha256").update(data).digest("hex");

function recorder() {
  const calls: { url: string; init: RequestInit; headers: Headers }[] = [];
  const fetch = (async (url: unknown, init: RequestInit = {}) => {
    calls.push({ url: String(url), init, headers: new Headers(init.headers) });
    return new Response("ok");
  }) as typeof globalThis.fetch;
  return { calls, fetch };
}

describe("cdnClient", () => {
  test("signs a JSON body", async () => {
    const { calls, fetch } = recorder();
    const body = JSON.stringify({ a: 1 });
    await cdnClient({ base: "https://site.example/", fetch }).fetch("/api/subscribe?x=1", { method: "POST", body });
    expect(calls[0]!.url).toBe("https://site.example/api/subscribe?x=1");
    expect(calls[0]!.headers.get("x-amz-content-sha256")).toBe(sha(body));
  });

  test("signs an empty POST and leaves a GET unsigned", async () => {
    const { calls, fetch } = recorder();
    const client = cdnClient({ base: "https://site.example", fetch });
    await client.fetch("/api/auth/logout", { method: "POST" });
    await client.fetch("/api/items");
    expect(calls[0]!.headers.get("x-amz-content-sha256")).toBe(sha(""));
    expect(calls[1]!.headers.has("x-amz-content-sha256")).toBe(false);
  });

  test("signs bytes and form bodies, and keeps a caller's digest", async () => {
    const { calls, fetch } = recorder();
    const client = cdnClient({ base: "https://site.example", fetch });
    await client.fetch("/u", { method: "PUT", body: new TextEncoder().encode("hello") });
    await client.fetch("/f", { method: "POST", body: new URLSearchParams({ a: "b" }) });
    await client.fetch("/k", { method: "POST", body: "x", headers: { "x-amz-content-sha256": "given" } });
    expect(calls[0]!.headers.get("x-amz-content-sha256")).toBe(sha("hello"));
    expect(calls[1]!.headers.get("x-amz-content-sha256")).toBe(sha("a=b"));
    expect(calls[2]!.headers.get("x-amz-content-sha256")).toBe("given");
  });

  test("refuses a host, an unsignable body and a missing base", async () => {
    const { fetch } = recorder();
    const client = cdnClient({ base: "https://site.example", fetch });
    await expect(client.fetch("https://evil.example/x")).rejects.toThrow("starting with");
    await expect(client.fetch("//evil.example/x")).rejects.toThrow("starting with");
    await expect(client.fetch("/x", { method: "POST", body: new FormData() })).rejects.toThrow("string, bytes");
    await expect(cdnClient({ fetch }).fetch("/x")).rejects.toThrow("No base");
  });
});
