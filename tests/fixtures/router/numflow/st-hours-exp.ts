import { FunctionRouter } from "@cloudgear/functions";
import { Stream } from "@cloudgear/stream";

export async function f() { return {}; }
new Stream("aws", "a", { retentionHours: 4.8e1 });
new FunctionRouter("aws").url("GET", "/f", f);
