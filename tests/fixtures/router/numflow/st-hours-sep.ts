import { FunctionRouter } from "@cloudgear/functions";
import { Stream } from "@cloudgear/stream";

export async function f() { return {}; }
new Stream("aws", "a", { retentionHours: 1_000 });
new FunctionRouter("aws").url("GET", "/f", f);
