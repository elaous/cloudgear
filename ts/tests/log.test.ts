import { expect, test } from "bun:test";
import { logFailure } from "../packages/functions/log.ts";

test("a logged failure keeps the code and place, never a value", () => {
  const lines: string[] = [];
  const quiet = console.error;
  console.error = (line: string) => void lines.push(line);
  try {
    logFailure("CG-002", new TypeError('no row for maria@example.com with card "4111 1111"'));
  } finally {
    console.error = quiet;
  }
  const out = lines.join("\n");
  expect(out).not.toContain("maria");
  expect(out).not.toContain("4111");
  expect(out).toContain("CG-002 cloudgear: handler error: TypeError:");
  expect(out).toContain("<email>");
  expect(out).toContain("log.test.ts:");
});
