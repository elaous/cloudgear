import { BlobStore } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

const uploads = new BlobStore("aws", "s3://crosslang-loops", { path: "incoming" });
const store = new SecretStore("aws", { service: "ssm", region: "eu-west-1" });
const tokens = store.path("/crosslang/loops");

export async function syncAll() {
  const names = await uploads.list("");
  for (const name of names) {
    await copyOne(name);
  }
  for (let i = 0; i < 3; i++) {
    tokens("RETRY_TOKEN");
  }
  tokens("SYNC_TOKEN");
  await uploads.put("done", "ok");
}

async function copyOne(name: string) {
  const body = await uploads.getText(name);
  await uploads.put(`${name}.copy`, body ?? "");
}

new FunctionRouter("aws").url("POST", "/sync", syncAll);
