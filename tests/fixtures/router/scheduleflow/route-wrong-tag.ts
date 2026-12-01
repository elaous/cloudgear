import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

function mycron(s: TemplateStringsArray) { return s.raw.join(""); }
export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: mycron`0 12 * * *` });
