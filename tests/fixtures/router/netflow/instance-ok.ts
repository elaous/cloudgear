import { FunctionRouter } from "@cloudgear/functions";
import { Network } from "@cloudgear/network";
import { Cache } from "@cloudgear/cache";
import { Instance } from "@cloudgear/instance";

export async function items() {
  return {};
}
export async function other() {
  return {};
}

new Instance("aws", "bastion", { size: "small", image: "ami-0123456789abcdef0", diskGb: 40, keyName: "ops", profile: "ops-profile", userData: "#!/bin/sh\necho hi", allowDestroy: true });
new FunctionRouter("aws").url("GET", "/items", items);
