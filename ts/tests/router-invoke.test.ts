import { afterEach, describe, expect, test } from "bun:test";
import { FunctionRouter, INVOKE_CONTENT_TYPE, response, VercelResponse, type FunctionRouterOptions, type RequestContext } from "@cloudgear/functions";

const FUNCTION_URL = "https://abc.lambda-url.us-east-1.on.aws/";
const credentials = async () => ({ accessKeyId: "AKIDEXAMPLE", secretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY" });

const echo = (input: object, context: RequestContext) => ({ input, context });

const router = (options: FunctionRouterOptions) =>
  new FunctionRouter("aws", options)
    .url("POST", "/items/{id}", echo, { name: "echo" })
    .url("GET", "/made", (_: unknown, res: typeof response) => res("new", { status: 201 }), { name: "made", response })
    .url("GET", "/written", (_: unknown, res: VercelResponse) => void res.status(202).send("ok"), { name: "written", response: VercelResponse })
    .url("GET", "/raw", () => ({}), { name: "raw", request: true })
    .url("GET", "/boom", () => {
      throw new Error("boom");
    }, { name: "boom" });

describe("router.url(name).invoke()", () => {
  const realFetch = globalThis.fetch;
  const lambda = process.env.AWS_LAMBDA_FUNCTION_NAME;
  afterEach(() => {
    globalThis.fetch = realFetch;
    if (lambda === undefined) delete process.env.AWS_LAMBDA_FUNCTION_NAME;
    else process.env.AWS_LAMBDA_FUNCTION_NAME = lambda;
  });

  const capture = () => {
    const calls: { url: string; headers: Headers; body: string; signal?: AbortSignal | null }[] = [];
    globalThis.fetch = (async (url: unknown, init: RequestInit = {}) => {
      calls.push({ url: String(url), headers: new Headers(init.headers), body: String(init.body), signal: init.signal });
      return Response.json({ remote: true }, { status: 201 });
    }) as typeof fetch;
    return calls;
  };

  const remote = (options: FunctionRouterOptions = {}) => router({ mode: "remote", endpoints: { "POST /items/{id}": FUNCTION_URL }, credentials, ...options });

  test("runs the function in process without listen()", async () => {
    const res = await router({ mode: "local" }).url("echo").invoke({ id: "7", at: new Date(0) }, { context: { auth: { subject: "me", claims: {} } } });
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ input: { id: "7", at: "1970-01-01T00:00:00.000Z" }, context: { auth: { subject: "me", claims: {} } } });
  });

  test("defaults the input to an empty object", async () => {
    const res = await router({ mode: "local" }).url("echo").invoke();
    expect(await res.json()).toEqual({ input: {}, context: {} });
  });

  test("passes the response helper or writer to the function", async () => {
    const local = router({ mode: "local" });
    expect((await local.url("made").invoke()).status).toBe(201);
    const written = await local.url("written").invoke();
    expect([written.status, await written.text()]).toEqual([202, "ok"]);
  });

  test("answers 500 when the function throws", async () => {
    const error = console.error;
    console.error = () => {};
    try {
      expect((await router({ mode: "local" }).url("boom").invoke()).status).toBe(500);
    } finally {
      console.error = error;
    }
  });

  test("sends a signed invoke envelope to the deployed function", async () => {
    const calls = capture();
    const signal = new AbortController().signal;
    const res = await remote().url("echo").invoke({ id: "7" }, { headers: { "x-token": "t" }, signal });
    expect(res.status).toBe(201);
    expect(await res.json()).toEqual({ remote: true });
    expect(calls).toHaveLength(1);
    const [call] = calls;
    expect(call!.url).toBe(FUNCTION_URL);
    expect(JSON.parse(call!.body)).toEqual({ input: { id: "7" }, context: {} });
    expect(call!.headers.get("content-type")).toBe(INVOKE_CONTENT_TYPE);
    expect(call!.headers.get("x-token")).toBe("t");
    expect(call!.headers.get("authorization")).toStartWith("AWS4-HMAC-SHA256 ");
    expect(call!.signal).toBe(signal);
  });

  test("does not sign when the router is not iam", async () => {
    const calls = capture();
    await remote({ authenticated: "none" }).url("echo").invoke();
    expect(calls[0]!.headers.get("authorization")).toBeNull();
  });

  test("names the failure with a code", async () => {
    const local = router({ mode: "local" });
    await expect(local.url("nope").invoke()).rejects.toThrow(/^CG-004 cloudgear: no route named "nope"; known routes: echo/);
    for (const input of [[1], null, "text"]) await expect(local.url("echo").invoke(input as object)).rejects.toThrow(/^CG-005 /);
    await expect(local.url("raw").invoke()).rejects.toThrow(/^CG-006 /);
    await expect(remote().url("made").invoke()).rejects.toThrow(/^CG-009 cloudgear: no deployed endpoint for "made" \(GET \/made\)/);
    globalThis.fetch = (async () => {
      throw new Error("connection refused");
    }) as unknown as typeof fetch;
    await expect(remote().url("echo").invoke()).rejects.toThrow(/^CG-010 cloudgear: invoke of "echo" failed: /);
  });

  test("drops headers that describe the undecoded body", async () => {
    globalThis.fetch = (async () => new Response("ok", { headers: { "content-encoding": "gzip", "content-length": "99", "x-kept": "1" } })) as unknown as typeof fetch;
    const res = await remote().url("echo").invoke();
    expect([res.headers.get("content-encoding"), res.headers.get("content-length"), res.headers.get("x-kept")]).toEqual([null, null, "1"]);
  });

  test("refuses headers that would break the envelope or signature", async () => {
    const calls = capture();
    for (const header of ["Content-Type", "X-Cloudgear-Route", "Host", "X-Amz-Date", "Authorization"]) {
      await expect(remote().url("echo").invoke({}, { headers: { [header]: "x" } })).rejects.toThrow(/^CG-011 /);
    }
    expect(calls).toEqual([]);
    await remote({ authenticated: "none" }).url("echo").invoke({}, { headers: { Authorization: "Bearer t" } });
    expect(calls[0]!.headers.get("authorization")).toBe("Bearer t");
  });

  test("treats context and signal the same in both modes", async () => {
    const local = router({ mode: "local" });
    const context = { auth: { subject: "me", claims: { at: new Date(0) } } };
    const res = await local.url("echo").invoke({}, { context });
    expect(((await res.json()) as { context: { auth: { claims: { at: string } } } }).context.auth.claims.at).toBe("1970-01-01T00:00:00.000Z");
    await expect(local.url("echo").invoke({}, { signal: AbortSignal.abort() })).rejects.toThrow(/^CG-010 /);
  });

  test("refuses values that are not JSON", async () => {
    const cycle: Record<string, unknown> = {};
    cycle.self = cycle;
    for (const input of [cycle, { n: 1n }, new Map(), new Set()]) await expect(router({ mode: "local" }).url("echo").invoke(input)).rejects.toThrow(/^CG-005 /);
  });

  test("registers, not looks up, when a path argument is undefined", () => {
    const missing = undefined as unknown as string;
    expect(() => new FunctionRouter("aws").url("GET", missing, echo)).toThrow();
  });

  test("refuses to run in process inside a function unless mode is local", async () => {
    process.env.AWS_LAMBDA_FUNCTION_NAME = "caller";
    await expect(router({ endpoints: {} }).url("echo").invoke()).rejects.toThrow(/^CG-009 /);
    await expect(router({ endpointsFile: "/nonexistent/endpoints.json" }).url("echo").invoke()).rejects.toThrow(/^CG-007 /);
    expect((await router({ mode: "local" }).url("echo").invoke()).status).toBe(200);
  });
});
