import { FunctionRouter } from "@cloudgear/functions";

export async function reads() {
  return { v: process.env.OPT_VALUE };
}

new FunctionRouter("aws", { optionalEnv: ["OPT_VALUE", , "B"] }).url("GET", "/items", reads);
