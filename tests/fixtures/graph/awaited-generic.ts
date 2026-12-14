import { BlobStore } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";

const uploads = new BlobStore("aws", "s3://graph-awaited", { path: "in" });
const logs = new BlobStore("aws", "s3://graph-awaited", { path: "logs" });
const keep: BlobStore[] = [];

export async function sync(input: { names: string[] }) {
  for (const name of input.names) {
    await uploads.getJson<{ n: number }>(name);
  }
  await uploads.put("done", "ok");
  keep.push(logs);
  return { ok: true };
}

new FunctionRouter("aws").url("POST", "/sync", sync);
