import { bundleFunction, type BundleRequest } from "./bundle";

const request = JSON.parse(await Bun.stdin.text()) as BundleRequest;
try {
  const result = await bundleFunction(request);
  process.stdout.write(`${JSON.stringify(result)}\n`);
} catch (err) {
  process.stderr.write(`${(err as Error).message}\n`);
  process.exit(1);
}
