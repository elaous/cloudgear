import { describe, expect, test } from "bun:test";
import { Database } from "../packages/database";

describe("Database on aws", () => {
  test("accepts RDS options", () => {
    expect(() => new Database("aws", "main", { postgres: 16, size: "small", allowDestroy: true })).not.toThrow();
  });

  test("checks the name, size and neon-only options", () => {
    expect(() => new Database("aws", "1main")).toThrow("Invalid database name");
    expect(() => new Database("aws", "main", { size: "huge" as never })).toThrow("Unsupported database size");
    expect(() => new Database("aws", "main", { region: "aws-us-east-1" })).toThrow("region option is for neon");
    expect(() => new Database("neon", "main", { size: "small" })).toThrow("size and network options are for aws");
    expect(() => new Database("gcp" as never, "main")).toThrow("supported: neon, aws");
  });
});
