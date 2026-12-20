import { BlobStore } from "@cloudgear/blob";

const configs = new BlobStore("aws", "://nsconfig");

interface StoreConfig {
  bucket: string;
  enabled: boolean;
  secret(): string;
}

function configFromEnv(env?: Record<string, string | undefined>): StoreConfig {
  const source = env ?? {};
  return {
    bucket: source.BUCKET ?? "",
    enabled: source.ENABLED === "1",
    secret: () => "",
  } as StoreConfig;
}

function load(key: string) {
  return configs.get(key);
}

export { configFromEnv, load };
export type { StoreConfig };
