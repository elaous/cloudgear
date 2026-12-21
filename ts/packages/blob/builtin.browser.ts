import type { BlobDriver, BlobDriverFactory, BlobProvider } from "./driver";

export const BUILT_IN: Partial<Record<BlobProvider, () => Promise<BlobDriverFactory>>> = {};

export const memoryDriver = async (_location: string): Promise<BlobDriver> => {
  throw new Error("A blob driver needs Node");
};
