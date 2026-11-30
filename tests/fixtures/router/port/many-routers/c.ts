import { FunctionRouter } from "@cloudgear/functions";
export const cRouter = new FunctionRouter("aws");
cRouter.url("GET", "/c", async function cHandler() {
  return {};
});
