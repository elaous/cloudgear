import { BlobStore } from "@cloudgear/blob";
import { Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
import { FunctionRouter } from "@cloudgear/functions";

const files = new BlobStore("aws", "://cloudgear-example-uploads");

export async function save({ name, text }: { name: string; text: string }) {
  await files.put(name, text);
  return { name };
}

const dns = new DNS("gandi", "uploads.example.com", { zone: "example.com" });
const cert = new Cert("aws", dns);
const router = new FunctionRouter("aws", { cert, authenticated: "iam" });
router.url("POST", "/files/{name}", save);
router.listen();
