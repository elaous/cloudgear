import { attributes } from "./vendor/otel-utils/ts/report.mjs";

const messages = {
  "CG-001": "cloudgear: authentication failed",
  "CG-002": "cloudgear: handler error",
  "CG-003": "cloudgear: remote call failed",
} satisfies Record<string, string>;

const words = [
  "context", "deadline", "exceeded", "canceled", "dial", "tcp", "connection", "refused", "reset",
  "token", "expired", "signature", "accessdenied", "throttling", "resourcenotfound",
];

// Logs a request error without the values its text holds.
export function logFailure(code: keyof typeof messages, cause: unknown, route = ""): void {
  const report = attributes(messages, code, { cause, words });
  const thrown = [report["exception.type"], report["exception.message"]].filter(Boolean).join(": ");
  const what = [report["error.message"], route].filter(Boolean).join(" ");
  console.error(`${code} ${what}: ${thrown}\n${report["exception.stacktrace"]}`);
}
