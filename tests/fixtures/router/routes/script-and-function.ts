import { FunctionRouter } from "@cloudgear/functions";

export async function plain() { return {}; }
new FunctionRouter("aws").url("GET", "/a", "./handlers/plain.ts").url("GET", "/b", plain);
