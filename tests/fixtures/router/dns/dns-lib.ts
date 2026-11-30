import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";
import { BlobStore } from "@cloudgear/blob";

export const dns = new DNS("aws", "assets.example.com");
export const cert = new Cert("aws", dns);
export const bucket = new BlobStore("aws", "://lib-bucket");
