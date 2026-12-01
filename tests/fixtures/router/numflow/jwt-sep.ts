import { FunctionRouter, jwtAuth } from "@cloudgear/functions";

export async function me() {
  return {};
}

new FunctionRouter("aws", { authenticate: jwtAuth({ issuer: "https://login.example.com", clockToleranceSeconds: 1_0 }) }).url("GET", "/me", me);
