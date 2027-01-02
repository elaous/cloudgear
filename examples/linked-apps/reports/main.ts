import { BlobStore } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";

const files = new BlobStore("aws", "://cloudgear-example-uploads"); // cloudgear: dry

export async function summary() {
  const names = await files.list();
  return { files: names.length, from: process.env.UPLOADS_URL };
}

const router = new FunctionRouter("aws", {
  authenticated: "iam",
  functionOptions: { "env.UPLOADS_URL": "https://uploads.example.com" },
});
router.url("GET", "/summary", summary);
router.listen();
