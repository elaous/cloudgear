import { make, makeAsync, many, S } from "./lib/factory";

export function factoryResult() {
  const s = make();
  return s.go();
}

export async function awaited() {
  const s = await makeAsync();
  return s.go();
}

export function union(s: S | undefined) {
  return s?.go();
}

export function element() {
  const all = many();
  return all[0]!.go() + all.map((x) => x.go()).join("");
}
