import { describe, expect, test } from "bun:test";
import { FunctionRouter } from "@cloudgear/functions";

describe("foreign handler", () => {
  test("a zip is a route that runs only when deployed", async () => {
    const router = new FunctionRouter("aws", { mode: "local" });
    router.url("POST", "/hook", { zip: "./hook.zip", architecture: "arm64" });
    const response = await router.fetch(new Request("http://localhost/hook", { method: "POST" }));
    expect(response.status).toBe(500);
  });

  test("the route name option names the route and a zip is required", () => {
    const router = new FunctionRouter("aws", { mode: "local" });
    router.url("GET", "/a", { zip: "./a.zip" }, { name: "alpha" });
    expect(() => router.url("GET", "/c", { zip: "./c.zip" }, { name: "alpha" })).toThrow('Route name "alpha" is already used');
    expect(() => router.url("GET", "/b", { zip: "" })).toThrow("needs a zip");
  });
});
