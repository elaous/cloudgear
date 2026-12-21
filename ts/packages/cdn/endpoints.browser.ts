export const readDeployedCdn = (_domain: string): string | undefined => (globalThis as { location?: { origin?: string } }).location?.origin;
