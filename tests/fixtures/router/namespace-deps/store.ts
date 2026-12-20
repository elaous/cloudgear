import { BlobStore } from "@cloudgear/blob";

const bucket = new BlobStore("aws", "://nsbucket");

export function read(key: string) {
  return bucket.get(key);
}
