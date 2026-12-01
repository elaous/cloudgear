import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

const site = new BlobStoreWebSite("gcp", "gs://gcpflow-site", { cors: [{ origins: ["https://*.example.com"], methods: ["GET"] }] });
export const ping = () => ({});
new FunctionRouter("aws", { authenticated: "iam" }).url("GET", "/ping", ping);
