import { FunctionRouter } from "@cloudgear/functions";

export const router = new FunctionRouter("aws").url("GET", "/health", health).url("GET", "/me", me);

router.url("POST", "/run", run);
const healthRef = router.url("health");

export async function status() {
  await healthRef.invoke();
  return (await router.url("me").invoke({ from: "status" })).status;
}

export function health() {
  return "ok";
}

export function me() {
  return "me";
}

export function run() {
  return "run";
}
