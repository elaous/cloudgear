import { env } from "@cloudgear/core";
import { DNS } from "@cloudgear/dns";
import { BlobStore } from "@cloudgear/blob";
import { Cert, CDN } from "@cloudgear/cdn";
import { SecretStore } from "@cloudgear/secrets";
import { FunctionRouter, VercelResponse } from "@cloudgear/functions";

const domain = env`ENV_DOMAIN`;
const zone = env`ENV_ZONE`;

const $api = async () => {
  const secrets = new SecretStore("aws", { service: "ssm" });
  const secretEnv = secrets.path(env`ENV_SSM_PATH`);
  const dns = new DNS("gandi", `api.${domain}`, { zone });
  const cert = new Cert("aws", dns);
  const router = new FunctionRouter("aws", { authenticated: "iam", mode: "remote", region: "us-east-1" })
    .url("*", "/api/items", "./api/index.ts", { name: "items", request: true, response: VercelResponse, env: secretEnv({ DATABASE_URL: "DATABASE_URL" }) });
  return new CDN("aws", cert, { webAcl: true, router });
};

const $web = async () => {
  const dns = new DNS("gandi", `web.${domain}`, { zone });
  const cert = new Cert("aws", dns);
  const bucket = new BlobStore("aws", `s3://web.${domain}`);
  return new CDN("aws", cert, { webAcl: true, bucket });
};

export { $api, $web };
