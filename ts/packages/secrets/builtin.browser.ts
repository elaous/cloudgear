import type { SecretDriver, SecretDriverFactory } from "./driver";

export const BUILT_IN: Record<string, () => Promise<SecretDriverFactory>> = {};

export const memoryDriver = async (): Promise<SecretDriver> => {
  throw new Error("A secret driver needs Node");
};
