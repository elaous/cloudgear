import type { DnsDriver, DnsDriverFactory, DnsProvider } from "./driver";

export const BUILT_IN: Record<DnsProvider, () => Promise<DnsDriverFactory>> = {
  gandi: async () => (await import("./drivers/gandi")).createGandiDriver,
  vercel: async () => (await import("./drivers/vercel")).createVercelDriver,
  aws: async () => (await import("./drivers/route53")).createRoute53Driver,
};

export const memoryDriver = async (zone: string): Promise<DnsDriver> => (await import("./drivers/memory")).createMemoryDriver(zone);
