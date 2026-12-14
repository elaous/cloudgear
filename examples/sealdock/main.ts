import { BlobStore } from "@cloudgear/blob";

export const sealdock = new BlobStore("aws", "://sealdock", { options: { object_lock: "true" } });
