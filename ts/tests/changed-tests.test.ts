import { describe, expect, test } from "bun:test";
import { planTests } from "../scripts/changed-tests";

describe("planTests", () => {
  test("documentation alone runs nothing", () => {
    expect(planTests(["README.md", "LICENSE", ".github/PULL_REQUEST_TEMPLATE.md"])).toMatchObject({ mode: "none", tests: [] });
  });

  test("manifests, lockfile, scripts, workflows and fixtures run everything", () => {
    for (const file of ["package.json", "bun.lock", "tsconfig.json", "ts/scripts/changed-tests.ts", ".github/workflows/pr.yml", "tests/fixtures/router/a.ts"]) {
      expect(planTests([file]).mode).toBe("all");
    }
  });

  test("a changed test runs itself", () => {
    expect(planTests(["ts/tests/table.test.ts"])).toMatchObject({ mode: "targeted", tests: ["ts/tests/table.test.ts"] });
  });

  test("a leaf module runs the tests that import it", () => {
    const plan = planTests(["ts/packages/table/index.ts"]);
    expect(plan.mode).toBe("targeted");
    expect(plan.tests).toContain("ts/tests/table.test.ts");
  });

  test("a widely imported module runs everything", () => {
    expect(planTests(["ts/packages/debug/index.ts"]).mode).toBe("all");
  });

  test("an unknown or deleted source file runs everything", () => {
    expect(planTests(["ts/packages/does-not-exist.ts"]).mode).toBe("all");
  });

  test("a deleted file runs everything", () => {
    expect(planTests(["ts/tests/deleted-long-gone.test.ts"]).mode).toBe("all");
  });

  test("a quoted non-ASCII path runs everything", () => {
    expect(planTests(['"ts/tests/caf\\303\\251.test.ts"']).mode).toBe("all");
  });
});
