import { FunctionRouter } from "@cloudgear/functions";
export const bRouter = new FunctionRouter("aws");
bRouter.url("GET", "/b", async function bHandler() {
  return {};
});
