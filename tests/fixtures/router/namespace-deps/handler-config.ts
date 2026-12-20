import * as config from "./config.ts";

export default async function handler() {
  const settings = config.configFromEnv();
  if (settings.enabled) {
    return config.load(settings.bucket);
  }
  return null;
}
