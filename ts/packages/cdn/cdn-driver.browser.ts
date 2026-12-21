export type { CdnDriver, CdnInfo, CdnProvider } from "./cdn-driver";

export async function createCdnDriver(): Promise<never> {
  throw new Error("A CDN driver needs Node; the browser client calls its own origin");
}

export function registerCdnDriver(): void {
  throw new Error("A CDN driver needs Node");
}
