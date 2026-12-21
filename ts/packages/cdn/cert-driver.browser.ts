export type { CertDriver, CertInfo, CertProvider } from "./cert-driver";

export async function createCertDriver(): Promise<never> {
  throw new Error("A certificate driver needs Node");
}
