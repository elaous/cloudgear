import * as R from "./router";

export async function extra() {
  return {};
}
R.router.url("GET", "/extra", extra);
