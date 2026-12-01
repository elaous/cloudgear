import { FunctionRouter } from "@cloudgear/functions";
import { Stream } from "@cloudgear/stream";

export async function f() { return {}; }
new Stream("aws", "a", { shards: 2.0, mode: "provisioned" });
new FunctionRouter("aws").url("GET", "/f", f);
