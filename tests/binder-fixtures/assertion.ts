export function assertion() {
  const env = <any>process.env;
  return env.ASSERTED_V ?? (process as any).env.CAST_V;
}
