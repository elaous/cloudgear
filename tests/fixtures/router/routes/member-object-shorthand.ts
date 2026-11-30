import { FunctionRouter } from "@cloudgear/functions";

const list = async () => ({});
export const handlers = { list };
new FunctionRouter("aws").url("GET", "/list", handlers.list);
