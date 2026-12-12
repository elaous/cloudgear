// Placeholders in the runtime fixtures: $repeat (string), $list (array), $hex (bytes), $number (non-finite) and $tags (map).
export function expand(value: unknown): any {
  if (Array.isArray(value)) return value.map(expand);
  if (value === null || typeof value !== "object") return value;
  const entries = Object.entries(value as Record<string, any>);
  if (entries.length === 1) {
    const [key, arg] = entries[0]!;
    if (key === "$repeat") return arg.unit.repeat(arg.count) + (arg.suffix ?? "");
    if (key === "$list") return Array.from({ length: arg.count }, () => arg.unit);
    if (key === "$hex") return new Uint8Array(Buffer.from(arg, "hex"));
    if (key === "$number") return Number(arg);
    if (key === "$tags") return Object.fromEntries(Array.from({ length: arg }, (_, i) => [`t${i}`, "v"]));
  }
  return Object.fromEntries(entries.map(([k, v]) => [k, expand(v)]));
}

export function withEnv<T>(name: string, value: string | null | undefined, run: () => T): T {
  const prior = process.env[name];
  if (value === null || value === undefined) delete process.env[name];
  else process.env[name] = value;
  try {
    return run();
  } finally {
    if (prior === undefined) delete process.env[name];
    else process.env[name] = prior;
  }
}
