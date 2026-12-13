import { describe, expect, test } from "bun:test";
import { createHandler, toFunctionUrlEvent } from "../packages/functions/drivers/gcp";
import { createHandler as createAwsHandler, type FunctionUrlEvent } from "../packages/functions/drivers/aws";
import { response } from "../packages/functions/http";

function reply() {
  const out = { status: 0, headers: {} as Record<string, string | string[]>, body: undefined as string | Uint8Array | undefined };
  const res = {
    status(code: number) {
      out.status = code;
      return res;
    },
    set(name: string, value: string | string[]) {
      out.headers[name] = value;
      return res;
    },
    send(body: string | Uint8Array) {
      out.body = body;
      return res;
    },
  };
  return { res, out };
}

describe("gcp handler", () => {
  test("serves a route", async () => {
    const handler = createHandler((input: { id: string }) => response({ id: input.id }, { status: 201 }), [{ method: "GET", path: "/o/{id}" }]);
    const { res, out } = reply();
    await handler({ method: "GET", url: "/o/7?x=1", headers: {} }, res);
    expect(out.status).toBe(201);
    expect(out.body).toBe('{"id":"7"}');
  });

  test("answers 404 for an unknown path", async () => {
    const handler = createHandler(() => ({}), [{ method: "GET", path: "/o" }]);
    const { res, out } = reply();
    await handler({ method: "GET", url: "/x", headers: {} }, res);
    expect(out.status).toBe(404);
  });

  test("answers 405 with Allow when the path matches another method", async () => {
    const handler = createHandler(() => ({}), [{ method: "GET", path: "/o" }]);
    const { res, out } = reply();
    await handler({ method: "POST", url: "/o", headers: {} }, res);
    expect(out.status).toBe(405);
    expect(out.headers.allow).toBe("GET, HEAD");
  });

  test("re-encodes parsed bodies", () => {
    const form = toFunctionUrlEvent({ method: "POST", url: "/", headers: { "content-type": "application/x-www-form-urlencoded" }, body: { a: "1", b: 2 } });
    expect(form.body).toBe("a=1&b=2");
    expect(toFunctionUrlEvent({ method: "POST", url: "/", headers: {}, body: {} }).body).toBe("");
    expect(toFunctionUrlEvent({ method: "POST", url: "/", headers: {}, body: [1] }).body).toBe("[1]");
  });

  test("answers 500 without leftover headers when a header is unsafe", async () => {
    const unhandled: unknown[] = [];
    const record = (err: unknown) => unhandled.push(err);
    process.on("unhandledRejection", record);
    const handler = createHandler(() => response({}, { headers: { "content-encoding": "gzip", "x-a": "b\r\nset-cookie: c=d" } }), [{ method: "GET", path: "/" }]);
    const { res, out } = reply();
    await handler({ method: "GET", url: "/", headers: {} }, res);
    await new Promise((resolve) => setTimeout(resolve, 0));
    process.off("unhandledRejection", record);
    expect(out.status).toBe(500);
    expect(out.headers).toEqual({ "content-type": "application/json" });
    expect(out.body).toBe('{"error":"Internal Server Error"}');
    expect(unhandled).toEqual([]);
  });

  test("does not throw when the response is already sent", async () => {
    const handler = createHandler(() => response({}), [{ method: "GET", path: "/" }]);
    const { res } = reply();
    const sent = {
      ...res,
      send() {
        throw new Error("write after end");
      },
      status() {
        throw new Error("headers already sent");
      },
    };
    await expect(handler({ method: "GET", url: "/", headers: {} }, sent)).resolves.toBeUndefined();
  });
});

describe("authenticate with non-Latin-1 header values", () => {
  const authenticate = async (req: Request) => (req.headers.get("authorization") === "Bearer good" ? { subject: "u", claims: {} } : null);
  const routes = [{ method: "GET" as const, path: "/me" }];

  const awsCall = (headers: Record<string, string>) =>
    createAwsHandler(() => ({ ok: true }), routes, { authenticate })({
      rawPath: "/me",
      rawQueryString: "",
      headers,
      requestContext: { http: { method: "GET" } },
    } as FunctionUrlEvent);

  test("aws answers 401 and 200 instead of failing", async () => {
    expect((await awsCall({ "x-name": "日本語" })).statusCode).toBe(401);
    expect((await awsCall({ "x-name": "日本語", authorization: "Bearer good" })).statusCode).toBe(200);
  });

  test("gcp answers 401 and 200 instead of 500", async () => {
    const handler = createHandler(() => ({ ok: true }), routes, { authenticate });
    for (const [headers, status] of [
      [{ "x-name": "日本語" }, 401],
      [{ "x-name": "日本語", authorization: "Bearer good" }, 200],
    ] as const) {
      const { res, out } = reply();
      await handler({ method: "GET", url: "/me", headers }, res);
      expect(out.status).toBe(status);
    }
  });
});
