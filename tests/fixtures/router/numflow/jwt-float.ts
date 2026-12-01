import { FunctionRouter, jwtAuth } from "@cloudgear/functions";

export async function me() {
  return {};
}

new FunctionRouter("aws", { authenticate: jwtAuth({ issuer: "https://login.example.com", clockToleranceSeconds: 1.5 }) }).url("GET", "/me", me);
