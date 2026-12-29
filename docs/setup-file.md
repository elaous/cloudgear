# The setup file

`setup.ts` declares an app's infrastructure once and is used in two ways. The declarations MUST be
written so that both uses work.

`cloudgear init` writes a starter one with a single route, and never overwrites an existing file (see
[cli.md](cli.md)). `cloudgear init setup.go` and `cloudgear init setup.py` write the Go and Python forms.

## Two behaviors

**1. Deploy time: the Go CLI reads it as source.** `cloudgear generate setup.ts` parses the file's syntax
tree and writes the config (`cloudgear.prototxt`) from the `DNS`, `Cert`, `CDN`, `BlobStore`,
`SecretStore` and `FunctionRouter` declarations and the handlers they name. `plan` and `apply` then
work from that config. The CLI does not run the file, so declarations MUST use literal arguments,
variables initialized with `new ...(...)` and the `env` tag, as [generate.md](generate.md) describes.

**2. Run time: the TypeScript, Go and Python packages return clients.** An app that imports the file
and the packages gets the infrastructure as objects for its provider:

| Declaration | At run time |
| --- | --- |
| `new CDN("aws", cert, { bucket })` | a CloudFront client: `url()`, `status()` and `fetch(path)` for objects |
| `new CDN("aws", cert, { router })` | the same client; `fetch(path, init)` calls the router through the CDN and adds `x-amz-content-sha256` to writes |
| `new FunctionRouter("aws")` | without a CDN, the function URL of each route by name, path, or path and method, through `router.fetch` |
| `new BlobStore("aws", "s3://name")` | an S3 client |
| `new DNS(...)` | the domain |
| `new SecretStore(...)` | a reader of the store's secrets |

Wrap the declarations in a function that returns the client, so importing the file does not
`await` at module level:

```ts
const $api = async () => {
  const router = new FunctionRouter("aws", { authenticated: "iam" }).url("*", "/api/items", "./api/index.ts", { request: true });
  const cdn = new CDN("aws", cert, { webAcl: true, router });
  await cdn.url();
  return cdn;
};
export { $api };
```

## Environment variables

- `env\`NAME\`` is a deploy-time variable. `generate` keeps it as `${NAME}` in the config, and `apply`
  reads the value from the environment.
- `process.env` MAY be used in `setup.ts` for a value that only `generate` needs.
- Where there is no `process` (a browser), `env\`NAME\`` returns the literal `${NAME}` and does not
  throw. Code MUST NOT read a deployed value from it in a browser.

## In a browser

Each runtime package has a `browser` entry that replaces the Node-only parts, so a bundler such as
Vite can bundle `setup.ts`:

- driver loading (AWS and Google SDKs, Gandi, Vercel, memory drivers) is empty: no provider SDK enters the bundle;
- `endpoints.json` is not read from disk: `cdn.url()` returns the page's origin, so calls go through
  the site CDN without CORS;
- the digest header uses Web Crypto, so `cdn.fetch` works with the same call in Node and a browser;
- `VercelResponse` is a marker class, and signing requests to a function URL throws.

Declarations compile into the bundle, so the bundle holds the strings they contain (routes, handler
paths, bucket, domain and secret names). Route handlers SHOULD be script paths such as `"./api/index.ts"`,
not imported functions, so handler code and what it imports stay out of the bundle.

Code that does not import `setup.ts` MAY use the smaller client:

```ts
import { cdnClient } from "@cloudgear/cdn/client";

const api = cdnClient(); // the page's origin; pass { base } for another host
await api.fetch("/api/subscribe", { method: "POST", body: JSON.stringify({ email }) });
```

`ts/tests/browser-bundle.test.ts` fails if a Node module or an SDK reaches the browser bundle.
