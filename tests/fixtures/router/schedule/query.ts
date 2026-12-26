import { FunctionRouter, cron } from "@cloudgear/functions";

export default async function job(request: { query: Record<string, string> }) {
  return { job: request.query.job };
}

new FunctionRouter("aws").url("GET", "/api/cron", "./query.ts", {
  request: true,
  schedule: [
    { cron: cron`12 6 3 * *`, query: { job: "export" } },
    { cron: cron`33 2 * * *`, query: { job: "export", task: "compress" } },
    cron`0 0 * * *`,
  ],
});
