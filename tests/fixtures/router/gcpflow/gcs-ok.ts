import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

const site = new BlobStoreWebSite("gcp", "gs://gcpflow-site", { options: { project: "my-proj-123", location: "US", storage_class: "COLDLINE", public_read: "true", versioning: "true" } });
export const ping = () => ({});
new FunctionRouter("aws", { authenticated: "iam" }).url("GET", "/ping", ping);
