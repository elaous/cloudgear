export type AwsCredentials = { accessKeyId: string; secretAccessKey: string; sessionToken?: string };
export type AwsCredentialsProvider = () => Promise<AwsCredentials>;

export const regionFromUrl = (_url: string): string | undefined => undefined;

export async function signFunctionUrlRequest(): Promise<never> {
  throw new Error("Signing a function URL request needs Node");
}
