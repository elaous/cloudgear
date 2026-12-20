# Blob storage and static websites

## Runtime: `BlobStore`

`BlobStore` is a provider-neutral wrapper. It parses the URI, resolves the
physical location and implements the common methods (`get`, `getText`,
`getJson`, `exists`, `put`, `delete`, `list`) on top of a `BlobDriver`:

```ts
interface BlobDriver {
  get(key): Promise<Uint8Array | null>;
  put(key, data, contentType?): Promise<void>;
  delete(key): Promise<void>;
  list(prefix): Promise<string[]>;
  exists(key): Promise<boolean>;
}
```

`new BlobStore(provider, uri, { path })` confines a store to a key prefix
(`path: "/img-cache/"`): every key is stored under `img-cache/`, `list()`
strips it again, and `cloudgear generate` scopes the function's IAM policy to
that prefix (object access to `bucket/img-cache/*`, listing with an
`s3:prefix` condition). Two stores may share a bucket with different paths.
`path` MUST be a string literal. `store.url(key?)` returns
`https://<bucket>/<path><key>` for a bucket named after the domain that serves
it (`s3://assets.example.com`). The key's segments are URL-encoded but not
normalized (`a/../b` stays as written), the bucket is its physical name once
deployed, and nothing is requested. A CDN that serves a dotted bucket may fail
its HTTPS connection to S3 (not checked against real AWS); `generate` warns.
On AWS, a missing key in a prefix-scoped store may surface as `AccessDenied` instead of `null`, because S3 only
answers "not found" to callers that can list the whole bucket; this has not
been checked against a real bucket.

Drivers live in `ts/packages/blob/drivers/` and load on first use, so an app
only imports the SDK of the provider it uses. `aws` (`drivers/s3.ts`, needs
`@aws-sdk/client-s3`) is built in; add another with
`registerBlobDriver("gcp", (location) => new MyGcsDriver(location))`.
`uri` is `"://name"` or `"<scheme>://name"` (the scheme MUST match the
provider: `s3`, `gs`, `az`). `CLOUDGEAR_BLOB_DRIVER=memory` swaps in an
in-memory driver for local runs and tests.

`await store.client()` returns the provider's own client for the store (an `S3Client`
on `aws`, bound to the store's `region`, created on first use and then reused), for
calls the wrapper does not have, such as presigned URLs or multipart uploads. The
bucket is `store.location`, and with a `path` the key prefix is `store.path`: the client
does not add either. cloudgear cannot see what a client does, so a function that calls
`client()` is granted every access to the store, with a warning, unless `grant(store, ...)`
narrows it, and a method with a `@policy` cannot call it (the policy cannot bound the client).
The in-memory driver has no client, and `client()` throws there. The `aws` types come from
`@aws-sdk/client-s3`, which cloudgear installs.

Deployed functions find the physical store through the env var
`BlobStore.envVarFor(name)` (`CLOUDGEAR_BLOB_<NAME>`), which `cloudgear
generate` writes into the config and `BlobStore.location` reads.

## Static websites: `BlobStoreWebSite`

`BlobStoreWebSite` is a `BlobStore` that also serves a static website. Give it to a
`CDN` as its `bucket`, as you would a `BlobStore`.

```ts
import { BlobStoreWebSite } from "@cloudgear/blob";

const site = new BlobStoreWebSite("aws", `s3://web.${process.env.ENV_DOMAIN}`, {
  errorDocument: "404.html",
  files: { dir: "./dist", exclude: ["**/*.map"], cacheControl: [{ match: "assets/**", value: "public, max-age=31536000, immutable" }] },
  cors: [{ origins: [`https://web.${process.env.ENV_DOMAIN}`], methods: ["GET", "HEAD"], maxAgeSeconds: 3600 }],
});
```

- `indexDocument` defaults to `index.html` and `errorDocument` is optional. Apply sets the
  bucket's website configuration from them. Changing a site back to a plain `BlobStore`
  removes the website configuration and the CORS rules.
- `cors` takes rules with `origins` (`"*"` or `https://example.com`, with at most one `*`
  each), `methods` (`GET`, `HEAD`, `POST`, `PUT`, `DELETE`), `headers`, `exposeHeaders` and
  `maxAgeSeconds`. Apply replaces the bucket's CORS rules with them and removes them if you
  drop `cors`.
- `files` names the directory to upload (`./x` is relative to the setup file, any other path
  to the project root, and it MUST stay inside the project) with `include` and `exclude`
  globs, `prune` and `cacheControl` rules (the first matching glob wins). A glob matches a
  path inside the directory, such as `assets/**` or `**/*.map`; it MUST NOT start with `./`,
  `/` or `!`, and a plain `assets` matches only a file called `assets`. `generate` reads the
  directory and stores a hash of the files and their count in the config. A symbolic link
  that would be uploaded is an error; excluded ones are skipped.
- `files.buildCommand` is a one-line shell command (at most 4096 characters) that builds the
  directory. `generate` runs it from the project root, with its own environment and its
  output streamed, before listing the files; a non-zero exit fails `generate`. The command is
  stored in the config as `site_build_command` and MUST NOT run in `plan`, `check` or
  `apply`. `generate --no-build` skips it.
- Everything is literal, as for `BlobStore`; strings may use environment variables as
  elsewhere in `setup.ts`. The provider is `aws` or `gcp`; a GCS site is written
  `new BlobStoreWebSite("gcp", "gs://name", { options: { location: "us-central1" }, ... })`.
- `plan` and `apply` list the directory again and show `site files: N new, N changed, N
  removed` for each site bucket. If the directory no longer matches the hash `generate`
  stored, they stop and ask you to run `generate` again. Without `prune`, files the site no
  longer holds are kept and shown as "no longer in the site (kept)".
- `apply` uploads new and changed files (a file is changed when its content, content type or
  cache header changed) with `ContentType`, `CacheControl` and a `sha256` metadata entry. It
  records what it uploaded in state, so with `prune: true` it deletes only those keys and never
  objects it did not upload. Removing `files` from a site with `prune: true` deletes the files it
  uploaded. Unchanged files are not uploaded again, and a file changed in the bucket by someone
  else is not noticed.
- `destroy` deletes the files `apply` uploaded and then the bucket; it still refuses a bucket
  that holds other objects. A versioned bucket with uploaded files is refused before anything
  is deleted, because cloudgear cannot delete object versions; empty it yourself first.
- A bucket you import is recorded and never changed, so its website settings, CORS rules and
  files are not applied; the import says so.
- Setting these needs `s3:PutBucketWebsite`, `s3:DeleteBucketWebsite`, `s3:PutBucketCORS`
  and `s3:DeleteBucketCORS` for the deploying principal, plus `s3:PutObject` for the files and
  `s3:DeleteObject` for `prune` and `destroy`, on top of the bucket permissions `apply`
  already uses.
- On GCS the website settings are the bucket's `website` metadata (`mainPageSuffix` and
  `notFoundPage`) and the CORS rules are its `cors` metadata. GCS has one list of response
  headers, so a rule's `headers` and `exposeHeaders` are joined into it. An origin MUST be a full
  origin or `*` alone on GCS (`generate` refuses `https://*.example.com`). A dropped error page or
  CORS rule is cleared on the bucket, and uploads and deletes are retried. Files are saved with
  their content type, `cacheControl` and a `sha256` custom metadata entry. The bucket stays
  private (public access prevention is enforced) and cloudgear's CDN serves AWS buckets only, so
  the website metadata only matters if you make the bucket public yourself. A versioned GCS
  bucket gets versioning after its files are uploaded. The deploying identity needs
  `storage.buckets.update`, `storage.objects.create` and `storage.objects.delete` on top of what
  `apply` already uses.
