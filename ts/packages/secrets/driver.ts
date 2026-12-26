import { isBrowser } from "@cloudgear/debug";
import { BUILT_IN, memoryDriver } from "./builtin";
import { SECRET_STORE_DEFAULTS, type SECRET_PROVIDERS, type SECRET_SERVICES } from "./schema.gen";
import { envName, parseSecretPath as splitSecretPath, secretName } from "./secrets.gen";

export type SecretProvider = (typeof SECRET_PROVIDERS)[number];
export type SecretService = (typeof SECRET_SERVICES)[number];

export interface SecretDriver {
  // Missing secrets are null, never an error.
  get(name: string): Promise<string | null>;
  getMany(names: string[]): Promise<Record<string, string>>;
  list(prefix: string): Promise<Record<string, string>>;
  names(prefix: string): Promise<string[]>;
  put(name: string, value: string): Promise<void>;
}

export interface SecretDriverOptions {
  service?: SecretService;
  region?: string;
  kmsKey?: string;
}

export type SecretDriverFactory = (options: SecretDriverOptions) => SecretDriver | Promise<SecretDriver>;

export const DEFAULT_SERVICE: SecretService = SECRET_STORE_DEFAULTS.service;

const factories = new Map<string, SecretDriverFactory>();

export function registerSecretDriver(provider: SecretProvider, service: string, factory: SecretDriverFactory): void {
  factories.set(`${provider}/${service}`, factory);
}

export async function createSecretDriver(provider: SecretProvider, options: SecretDriverOptions = {}): Promise<SecretDriver> {
  if (globalThis.process?.env.CLOUDGEAR_SECRETS_DRIVER === "memory") return memoryDriver();
  const key = `${provider}/${options.service ?? DEFAULT_SERVICE}`;
  let factory = factories.get(key);
  if (!factory) {
    const load = BUILT_IN[key];
    if (!load) throw new Error(`No secret driver for "${key}"; register one with registerSecretDriver()`);
    factory = await load();
    factories.set(key, factory);
  }
  return factory(options);
}

export function parseSecretPath(path: string): { prefix: string; all: boolean } {
  if (isBrowser()) return { prefix: path, all: path.endsWith("/*") };
  return splitSecretPath(path);
}

export function assertSecretName(name: string): string {
  return secretName(name);
}

export function assertEnvName(name: string): string {
  return envName(name);
}
