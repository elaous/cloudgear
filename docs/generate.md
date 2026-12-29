# What `cloudgear generate` infers

Parses the app with the TypeScript compiler (it never executes it) starting
from the entry file and following imports:

| In code | Inferred (aws) |
| --- | --- |
| `new FunctionRouter("aws").url(method, path, fn)` | one `@aws.Lambda` per distinct `fn`, behind an IAM-protected function URL |
| `new BlobStore("aws", "://myblob")` | `@aws.S3` bucket `myblob` |
| `store.get/getText/getJson(...)` inside `fn` | `s3:GetObject`, `s3:ListBucket` (S3 answers 403 instead of "not found" without it) |
| `store.exists(...)` | `s3:GetObject`, `s3:ListBucket` |
| `store.put(...)` | `s3:PutObject` |
| `store.delete(...)` | `s3:DeleteObject` |
| `store.list(...)` | `s3:ListBucket` |

## Environment variables in `setup.ts`

Domains, DNS zones, bucket URIs and paths, and string options such as `region`
MAY be read from the environment, so one `setup.ts` serves every environment:

```ts
const domain = process.env.ENV_DOMAIN!;               // also Bun.env / import.meta.env
const dns = new DNS("gandi", `api.${domain}`, { zone: process.env.ENV_ZONE! });
const bucket = new BlobStore("aws", "s3://web." + domain);
```

`generate` resolves these from the shell, or from `--env-file <file>`, and
writes the resolved values to `cloudgear.prototxt`. The shell wins over the
file, including a variable the shell sets to an empty string.

It accepts string literals, templates, `+`, `??` / `||` defaults, `as` and `!`
wrappers, and `const` variables declared in the same file (imported constants
are not followed). An unset or empty variable is treated as unset: it takes
the `??` / `||` default, and without one `generate` fails naming the variable
and the line. A default never hides a left side that cannot be analyzed;
that is an error. Anything else that cannot be known without running the code
is rejected.

`cloudgear.prototxt` holds the resolved values and is normally committed, so
you MUST NOT read credentials into these fields, and you MUST run `generate`
with the same variables for each environment. `--env-file` applies to
`generate` only.

`BlobStore` methods map to provider-neutral accesses (`read`, `write`,
`delete`, `list`) in `BLOB_OPERATIONS`; `cli/internal/providers` maps those to each
provider's permissions.

Permissions are traced per function through every local function, method,
constructor and variable initializer it reaches, across files. A store
passed around as a value (an argument, an alias) gets every operation
granted, with a warning. A store used at module level, outside any
function, gets no inferred permission and a warning.

For access the analyzer cannot trace, declare it inside the function:

```ts
import { BlobStore, grant } from "@cloudgear/blob";

export async function viaRepo() {
  grant(store, "read"); // "read" | "write" | "delete" | "list"; a no-op at runtime
  return repo.read(); // store reaches repo through a constructor
}
```

When a function calls `grant(store, ...)`, that store is no longer widened
to every operation for being passed around; the granted accesses (plus any
direct calls) are used instead.

Alternatively declare a function's permissions with `@policy`, a method
decorator. TypeScript decorates class members, so the routed function is a
method of a class, either `static` on an exported class or an instance method
reached through an exported instance (`export const api = new Api(...)`, routed
as `api.read`; the receiver MUST be that exported variable itself, not an alias
or property, and the instance MAY live in another module; with several
instances of one class, each routed method belongs to one):

```ts
import { BlobStore, permissions, policy } from "@cloudgear/blob";

export class Local {
  @policy(bucket, { permissions: [permissions.Get, permissions.Put, permissions.List] })
  static async getObjects({ param }: { param: string }) { /* ... */ }
}
router.url("GET", "/objects/{param}", Local.getObjects);
```

The policy is the guard: those are exactly the function's permissions on that
store (even if unused), and `generate` fails if the function's code needs more
(for example calls `put` without `permissions.Put`), or passes the store to a
helper, which it cannot follow (declare `grant(store, ...)` inside to say what
the helper does). `permissions` are
`Get`, `Put`, `Delete` and `List` (`exists` needs `Get` and `List`); the store
and the list MUST be literal. It is a no-op at runtime.

Requirements the analyzer enforces:

- Exactly one `FunctionRouter` per app; provider, method and path MUST be
  string literals. `.url(...)` calls MUST be on the router variable or a
  chain from it (variables holding a chain result are followed); passing
  the router to a function, or exporting it, is rejected.
- A routed function MUST be a named, exported function (declaration or
  `const` arrow) in your project, or a method of an exported object
  (`export const local = { getObjects(input) { ... } }`), so it can be
  bundled on its own. Methods are bundled bound to their object, so `this`
  works. The routed function may share a module with the router: inside
  Lambda `listen()` does nothing.
- `new BlobStore(...)` MUST be assigned to a variable, with literal arguments
  (including the options' `path`); it MAY use any provider (see [Hybrid clouds](clouds.md#hybrid-clouds)).

Directives go in a comment on the declaration line or the line above it:

- `// cloudgear: dry`: the resource already exists; cloudgear never creates,
  updates or deletes it. Its physical name is the URI name.

Each function is bundled with `Bun.build` into
`.cloudgear/build/<name>/index.mjs`: the function's module, its whole import
tree and the `node_modules` it reaches, wrapped in the router's provider's
handler adapter (Lambda for `aws`, a Cloud Functions HTTP function for `gcp`).
Bundles target Node.js.

The output is `cloudgear.prototxt`, protobuf text format for the
`cloudgear.config.v1.Config` message in `proto/cloudgear/config/v1/config.proto`. This is
`examples/router-app`, cut down to one resource and one function:

```
# proto-file: cloudgear/config/v1/config.proto
# proto-message: cloudgear.config.v1.Config
# Generated by `cloudgear generate`. Do not edit by hand.

project: "router-app"
provider: "aws"
resource {
  name: "myblob"
  type: "@aws.S3"
  physical_name: "myblob"
  dry: true
  source: "server/api.ts:6"
}
function {
  name: "foo"
  type: "@aws.Lambda"
  physical_name: "router-app-foo"
  runtime: "nodejs22.x"
  memory_mb: 256
  timeout_s: 10
  source {
    file: "server/api.ts"
    export: "foo"
    input_type: "types.FooInput"
  }
  route {
    method: "POST"
    path: "/foo/{param}"
    name: "createFoo"
  }
  bundle {
    path: ".cloudgear/build/foo/index.mjs"
    sha256: "..."
  }
  permission {
    resource: "myblob"
    path: ""
    action: "s3:PutObject"
  }
  env {
    key: "CLOUDGEAR_BLOB_MYBLOB"
    value_from: "myblob"
  }
  reserved_concurrency: 0
}
authenticated: "iam"
```

### A finished zip, a handler and an architecture

A function entry can name a finished zip instead of a script bundle. This is for handlers that are not
TypeScript (polymorph's `docs/foreign-handlers.md` proposes how a setup declares one); `cloudgear generate` does not
write these fields yet, and it rewrites the whole config, so running it drops a function you added by hand (the
header of a generated config says not to edit it); `plan` and `apply` honor the fields in a config you write:

```
function {
  name: "report"
  type: "@aws.Lambda"
  runtime: "provided.al2023"
  handler: "bootstrap"
  architecture: "arm64"
  source { file: "report" export: "main" }
  bundle { path: "bin/report.zip" sha256: "..." archive: true }
  ...
}
```

`source` is required by the decoder and is only a label for an archive function.

- With `archive: true` the Lambda driver uploads the zip as it is, instead of wrapping a script as `index.mjs`.
  The zip MUST contain whatever the runtime needs (for `provided.al2023` an executable `bootstrap`; cloudgear's zip
  writer never sets an executable mode, so the user builds the zip). The function MUST NOT have `include`, and it
  MUST have a `handler`.
- `sha256` is the SHA-256 of the zip file. It is checked when the function is created or updated, as for a script
  bundle, so a changed file is caught after earlier resources were applied.
- A zip is uploaded in the request, which Lambda limits to 50 MB; cloudgear has no S3 upload path, so a larger zip
  fails at AWS, after earlier resources were applied.
- A function from a finished zip does not get the `NODE_OPTIONS` variable that script bundles get.
- Removing `architecture` from the config puts the function back on `x86_64`, Lambda's default.
- A new `handler` is a configuration change; a new `architecture` (`x86_64` or `arm64`) is a code change, because
  Lambda sets the architecture with the code. A script bundle can set `architecture` too and keeps `index.handler`.
- `cloudgear import` of a function whose handler differs from the config's says so in a note.
- Only `@aws.Lambda` takes these fields; `plan` refuses them for a Cloud Function.

## Environment variables the code reads

`cloudgear generate` also scans what each function's code reads from the
environment (`process.env.X`, `process.env["X"]`, `Bun.env.X`, `import.meta.env.X`
and destructuring), and does two things with it:

- It adds each variable to `local.env` beside the config (`--local-env <file>` picks
  another file, relative to the current directory, and the directory is created if missing;
  `--no-local-env` skips it and wins over `--local-env`). A required variable gets a line `NAME=`;
  an optional one a commented line `# NAME=`. Variables the platform sets (`AWS_*`,
  `TZ`, `NODE_ENV` and the like) and ones cloudgear sets for the function are left out.
  The file is created if it does not exist. Existing lines are never changed or removed,
  and a name that already appears, even commented out, is not added again. It is meant for
  local development and holds names only until you fill in values, so keep it out of the
  repository.
- It fails when a required variable reaches the function by no route (see below), after
  writing the config and `local.env`, and lists each variable with the function and files that
  read it. `--allow-missing-env` generates anyway. A variable counts as provided when cloudgear
  sets it (`resource`), a `functionOptions` entry sets it (`option`), a secret binding names it
  (`secret`), a `/*` secret path may hold it (`secret-wildcard`) or the platform sets it
  (`platform`). A value in `local.env` does not count: deployed functions never read that file.

An older `cloudgear.env.json` beside the config is deleted by `generate`.

- The scan follows the code the function runs: its body, what that calls
  (including helpers in other project files), and the top-level code of every
  project file it imports, which runs when the function loads. Other functions
  that merely share its file are not included. A dynamic `import("./x.ts")` or a
  `require("./x.ts")` with a literal specifier is followed, and counts all of that
  file. `node_modules`, a computed `import(name)`, a specifier that does not resolve
  to a project file, and type-position `import("x")` are not followed. `process.env`, `Bun.env`,
  `globalThis.process.env`, `import.meta.env`, casts, and one-step aliases
  (`const env = process.env`) are understood.
- A variable is `required` unless every read has a fallback (`?? x`, `|| x`,
  `??=`), is compared (`=== "production"`, `!== undefined`), is a presence check
  (`if (process.env.X)`, `Boolean(...)`, `typeof`, `?.`) or has a destructuring
  default. A check that throws or exits (`if (!process.env.X) throw ...`) makes it
  required. Assigning or deleting a variable is not a read. `provided` says how it reaches the function: `resource`
  (set by cloudgear), `option` (`functionOptions: { "env.X": "..." }`), `secret`
  (an `env` binding), `secret-wildcard` (a `/*` path may hold it), `platform`
  (`AWS_*`, `LAMBDA_*`, `TZ`, `NODE_ENV`, `CI` and the like) or `null`.
- A variable the code tolerates being unset in a way the scan cannot see (for
  example one passed to a library that accepts `undefined`) is listed in the
  router's `optionalEnv: ["TRACING_DSN"]` (string literals), so it is no longer
  required. A conversion before a fallback (`Number(process.env.X) || 0`) is
  already optional.
- A computed read (`process.env[name]`) or a spread is warned about by `generate`;
  those variables cannot be listed or checked.
- `cloudgear apply` refuses to deploy while a declared secret is not stored (see
  `cloudgear secrets list`). Pass `--skip-env-check` to deploy anyway. Checking that
  secrets are stored needs list access to the store (`ssm:GetParametersByPath` for SSM,
  `secretsmanager:ListSecrets` for Secrets Manager, and `kms:Decrypt` for a named key);
  without it `apply` explains and suggests the flag.

**DNS check.** `cloudgear check-dns` (which `apply` runs first) looks up public DNS for what the plan creates or changes. It blocks
when a CDN or API host that is about to be created already resolves to something (a wildcard record that answers for
any name is ignored), and when neither the DNS zone of a CDN, API or certificate nor any parent of it has name servers.
A lookup that fails (timeout, no resolver) is a warning, not a block. It is skipped when a `CLOUDGEAR_*_DRIVER` fake is set. Pass
`--skip-dns-check` to deploy anyway.

### Deploy-time references: env`NAME`

`env` throws when the variable is unset. Module-level code runs inside the deployed function too, so a handler that uses a `BlobStore` whose URI contains `env` MUST receive that variable in its runtime environment, or it fails at cold start.

A `cloudgear.prototxt` generated before this feature that contains a literal `${` MUST be regenerated: the loader now reads `${NAME}` as a reference and `$${` as a literal `${`.

`process.env.X` is read by `generate` and its value is written to `cloudgear.prototxt`. For a config that is
committed and MUST NOT carry a domain, account or bucket name, use the `env` tag from `@cloudgear/core`:

```ts
import { env } from "@cloudgear/core";

const domain = env`ENV_DOMAIN`;
const dns = new DNS("gandi", `web.${domain}`, { zone: env`ENV_ZONE` });
const bucket = new BlobStore("aws", `s3://web.${domain}`);
```

`generate` keeps `web.${ENV_DOMAIN}` in the config and needs no value. The tag takes a plain variable name
(letters, digits and `_`, not starting with a digit), and it MUST be the `env` that `@cloudgear/core` exports
(an alias is fine). It works in DNS domains and zones, BlobStore URIs, `region` options and `SecretStore.path`.
A DNS domain that uses `env` MUST be given an explicit `zone`.

Every command that loads the config (`plan`, `apply`, `import`, `destroy`, `check-dns`, `secrets`, `invalidate`
and the attached-origin sync after `import`) replaces each `${NAME}` inside a quoted string from the shell, and
fails naming every variable that is unset or empty. It then checks what only the values show: a host name MUST
be lowercase without a trailing dot, a domain MUST be inside its zone, a region MUST look like `eu-west-1`, a
secret path MUST be a valid path and an S3 bucket name MUST be valid. The state and the printed plan hold the
replaced values.

`generate` writes any other `${` it finds in a value as `$${`, and replacing turns `$${NAME}` back into a
literal `${NAME}`, so a command or header that contains `${HOME}` is unaffected. At run time under Bun, `env`
returns the variable's value and throws when it is unset. The Go CLI implements `env`; the TypeScript CLI does not.
