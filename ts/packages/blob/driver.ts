import { parseBlobUri as blobName, s3BucketName } from "./blob.gen";
import { BUILT_IN, memoryDriver } from "./builtin";
import type { BLOB_PROVIDERS } from "./schema.gen";

export type BlobProvider = (typeof BLOB_PROVIDERS)[number];
export type BlobData = string | Uint8Array;

export interface BlobDriver {
  get(key: string): Promise<Uint8Array | null>;
  put(key: string, data: Uint8Array, contentType?: string): Promise<void>;
  delete(key: string): Promise<void>;
  list(prefix: string): Promise<string[]>;
  exists(key: string): Promise<boolean>;
  // The provider's own client (an S3Client for aws), when the driver has one.
  readonly client?: unknown;
}

export interface BlobDriverOptions {
  region?: string;
}

export type BlobDriverFactory = (location: string, options: BlobDriverOptions) => BlobDriver | Promise<BlobDriver>;

export const URI_SCHEMES: Record<BlobProvider, string> = { aws: "s3", gcp: "gs", azure: "az" };

const factories = new Map<BlobProvider, BlobDriverFactory>();

// The driver that ships with cloudgear for a provider, if there is one.
export async function builtInBlobDriver(provider: BlobProvider): Promise<BlobDriverFactory | undefined> {
  return BUILT_IN[provider]?.();
}

export function registerBlobDriver(provider: BlobProvider, factory: BlobDriverFactory): void {
  factories.set(provider, factory);
}

export async function createBlobDriver(provider: BlobProvider, location: string, options: BlobDriverOptions = {}): Promise<BlobDriver> {
  if (globalThis.process?.env.CLOUDGEAR_BLOB_DRIVER === "memory") return memoryDriver(location);
  let factory = factories.get(provider);
  if (!factory) {
    factory = await builtInBlobDriver(provider);
    if (!factory) throw new Error(`No blob driver for provider "${provider}"; register one with registerBlobDriver()`);
    factories.set(provider, factory);
  }
  return factory(location, options);
}

export const S3_BUCKET_NAME = /^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/;

export function assertS3BucketName(name: string): void {
  s3BucketName(name);
}

export function parseBlobUri(provider: BlobProvider, uri: string): string {
  // Unset env vars reach here from untyped callers.
  return blobName(provider, `${uri}`);
}
