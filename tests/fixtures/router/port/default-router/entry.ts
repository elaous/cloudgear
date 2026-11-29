import r from "./router";

export async function extra() {
  return {};
}
r.url("GET", "/extra", extra);
