import { describe, expect, test } from "bun:test";
import fs from "node:fs";
import path from "node:path";
import { analyzeApp } from "../src/analyze/app";

const root = path.join(import.meta.dir, "..");

function analyze(body: string) {
  return () => {
    const dir = fs.mkdtempSync(path.join(root, "tests", "tmp-go-only-"));
    try {
      const entry = path.join(dir, "app.ts");
      fs.writeFileSync(
        entry,
      `import { FunctionRouter } from "@cloudgear/functions";
import { Table } from "@cloudgear/table";
import { Database } from "@cloudgear/database";
import { DNS } from "@cloudgear/dns";
import { Mailer } from "@cloudgear/mail";
${body}
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f);
`,
    );
      analyzeApp(entry);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  };
}

describe("classes only the Go CLI reads", () => {
  test("a Table is refused with a pointer to the Go build", () => {
    expect(analyze('const orders = new Table("aws", "orders", { partitionKey: "id" });')).toThrow("Table is read only by the Go CLI");
  });

  test("a Mailer is refused with a pointer to the Go build", () => {
    expect(analyze('const mail = new Mailer("aws", new DNS("aws", "example.com"));')).toThrow("Mailer is read only by the Go CLI");
  });

  test("an aws Database is refused with a pointer to the Go build", () => {
    expect(analyze('const db = new Database("aws", "main");')).toThrow("a Database on aws (RDS) is read only by the Go CLI");
  });
});
