import { describe, expect, test } from "bun:test";
import { createHandler, toFunctionUrlEvent } from "../packages/functions/drivers/gcp";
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

  test("re-encodes parsed bodies", () => {
    const form = toFunctionUrlEvent({ method: "POST", url: "/", headers: { "content-type": "application/x-www-form-urlencoded" }, body: { a: "1", b: 2 } });
    expect(form.body).toBe("a=1&b=2");
    expect(toFunctionUrlEvent({ method: "POST", url: "/", headers: {}, body: {} }).body).toBe("");
    expect(toFunctionUrlEvent({ method: "POST", url: "/", headers: {}, body: [1] }).body).toBe("[1]");
  });

  test("answers 500 when a header cannot be written", async () => {
    const handler = createHandler(() => response({}, { headers: { "x-a": "b\r\nset-cookie: c=d" } }), [{ method: "GET", path: "/" }]);
    const { res, out } = reply();
    const strict = {
      ...res,
      set(name: string, value: string | string[]) {
        if (/[\r\n]/.test(String(value))) throw new TypeError("Invalid character in header content");
        return res.set(name, value);
      },
    };
    await handler({ method: "GET", url: "/", headers: {} }, strict);
    expect(out.status).toBe(500);
    expect(out.body).toBe('{"error":"Internal Server Error"}');
  });
});
