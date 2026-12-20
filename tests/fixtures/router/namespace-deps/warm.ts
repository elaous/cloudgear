export interface Deps {
  store: { read(key: string): Promise<unknown> };
}

export function warm(deps: Deps) {
  return deps.store.read("k");
}
