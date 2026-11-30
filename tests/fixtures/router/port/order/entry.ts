import { router } from "./router";

export async function extra() {
  return {};
}
router.url("GET", "/extra", extra);
