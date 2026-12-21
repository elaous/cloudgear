import type { BlobDriver, BlobDriverFactory, BlobProvider } from "./driver";

export const BUILT_IN: Partial<Record<BlobProvider, () => Promise<BlobDriverFactory>>> = {
  aws: async () => (await import("./drivers/s3")).createS3Driver,
  gcp: async () => (await import("./drivers/gcs")).createGcsDriver,
};

export const memoryDriver = async (location: string): Promise<BlobDriver> => (await import("./drivers/memory")).createMemoryDriver(location);
