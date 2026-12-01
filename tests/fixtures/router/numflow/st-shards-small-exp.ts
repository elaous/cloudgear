import { FunctionRouter } from "@cloudgear/functions";
import { Stream } from "@cloudgear/stream";

export async function f() { return {}; }
new Stream("aws", "a", { shards: 5e-7 });
new FunctionRouter("aws").url("GET", "/f", f);
