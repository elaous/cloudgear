import { FunctionRouter, VercelResponse } from "@cloudgear/functions";

new FunctionRouter("aws")
  .url("*", "/api/items", "./api/index.ts", { name: "api-items", request: true, response: VercelResponse })
  .url("*", "/api/items/{id}", "./api/index.ts", { name: "api-item", request: true, response: VercelResponse });
