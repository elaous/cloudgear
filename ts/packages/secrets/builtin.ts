import type { SecretDriver, SecretDriverFactory } from "./driver";

export const BUILT_IN: Record<string, () => Promise<SecretDriverFactory>> = {
  "aws/ssm": async () => (await import("./drivers/ssm")).createSsmDriver,
  "aws/secretsmanager": async () => (await import("./drivers/secretsmanager")).createSecretsManagerDriver,
};

export const memoryDriver = async (): Promise<SecretDriver> => (await import("./drivers/memory")).createMemorySecretDriver();
