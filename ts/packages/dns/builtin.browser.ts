import type { DnsDriver, DnsDriverFactory, DnsProvider } from "./driver";

export const BUILT_IN = {} as Record<DnsProvider, () => Promise<DnsDriverFactory>>;

export const memoryDriver = async (_zone: string): Promise<DnsDriver> => {
  throw new Error("A DNS driver needs Node");
};
