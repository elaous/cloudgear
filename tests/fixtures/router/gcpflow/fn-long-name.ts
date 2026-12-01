import { FunctionRouter } from "@cloudgear/functions";

export async function aVeryLongFunctionNameThatKeepsGoingAndGoingUntilItPassesTheSixtyThreeCharacterLimitOfCloudFunctionIds() {
  return {};
}

new FunctionRouter("gcp", { project: "my-proj-123" }).url("GET", "/f", aVeryLongFunctionNameThatKeepsGoingAndGoingUntilItPassesTheSixtyThreeCharacterLimitOfCloudFunctionIds);
