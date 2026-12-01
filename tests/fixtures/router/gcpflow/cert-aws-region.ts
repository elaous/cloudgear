import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const bucket = new BlobStore("aws", "s3://my-site", { options: {  } });
const dns = new DNS("gandi", "www.example.org");
const cert = new Cert("aws", dns, { region: "eu-west-1" });
export const cdn = new CDN("aws", cert, { bucket });

export async function f() {
  return {};
}

new FunctionRouter("aws").url("GET", "/f", f);
