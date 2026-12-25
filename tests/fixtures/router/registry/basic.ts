import { FunctionRouter } from "@cloudgear/functions";
import { Registry } from "@cloudgear/registry";

new Registry("aws", "storefront/web", { scanOnPush: false, immutableTags: true, keepUntaggedDays: 30, allowDestroy: true });
new Registry("aws", "storefront/api", { keepUntaggedDays: false });
new Registry("aws", "storefront/worker");

export const ping = () => ({});
new FunctionRouter("aws", { authenticated: "iam" }).url("GET", "/ping", ping);
