# Command-line reference

Every `cloudgear` command and option. `cloudgear --help` prints the same list. For what `generate` infers from the code, see [generate.md](generate.md); for remote state, see [state.md](state.md); for adopting existing resources, see [import.md](import.md).

## Commands and options

```sh
cloudgear init               # write a starter setup.ts
cloudgear generate main.ts   # analyze the app -> cloudgear.prototxt, cloudgear.graph.svg + function bundles
cloudgear cost               # price the config and the store calls, as JSON (see cost.md)
cloudgear graph app-a app-b  # join several apps into one resource graph (see graph.md)
cloudgear plan               # diff the config against .cloudgear/state.json
cloudgear apply              # create/update/delete cloud resources
cloudgear import <name> [id] # adopt an existing resource instead of creating it
cloudgear invalidate [path]  # clear the CDN's cache
cloudgear dump-distributions # write each CloudFront distribution's live config as JSON
cloudgear destroy            # tear down everything cloudgear created
cloudgear secrets set|list   # store and check the secrets the app declares
cloudgear check-dns          # check public DNS for what the plan creates or changes (apply runs it first)
cloudgear state pull|push|unlock|show  # move, unlock or print the state (see state.md)
```

`init [setup.ts|setup.go|setup.py]` writes a starter setup file in the current directory (default: `setup.ts`)
that declares one AWS function answering `GET /health`. It prints the next steps and MUST NOT overwrite an
existing file. It installs nothing: the project MUST add the cloudgear packages ([install.md](install.md)), and a
Go or Python setup needs its zip at `build/app.zip` (`generate --build` builds the Go one). The Go starter is a
whole program, so its directory MUST NOT already have a `main` function.

`generate` writes the
config (`cloudgear.prototxt`), the resource graph (`cloudgear.graph.svg`) and its call counts
(`cloudgear.graph.json`) and its resources and links (`cloudgear.resources.json`, see [graph.md](graph.md)), adds the variables the functions
read to `local.env`, and writes the function bundles under `.cloudgear/build/`; `apply` keeps `.cloudgear/state.json` and
`.cloudgear/endpoints.json` next to the config. Try it on the example app:

```sh
cd examples/router-app
cloudgear generate main.ts   # 3 functions, 2 resources
cloudgear plan               # nothing is created; needs no AWS credentials
```

Options (the command an option applies to is in parentheses):

| Option | Meaning |
| --- | --- |
| `--config <file>` | Config file (default `cloudgear.prototxt`); `.cloudgear/` sits next to it |
| `--prices <file>` | Price book to use instead of the built-in one (`cost`; see [cost.md](cost.md)) |
| `--duration-ms <n>` | Assumed run time of one invocation (`cost`; default 100) |
| `--project <name>` | Project name that prefixes function names (`generate`; default: the `name` in the entry's `package.json`, else its directory name) |
| `--invoker <arn>` | IAM principal allowed to call the functions (`generate`, repeatable; see [Authentication](app.md#authentication)) |
| `--reserved-concurrency <n>` | Cap each function's concurrent executions (`generate`) |
| `--region <region>` | Cloud region (default `$AWS_REGION` or `$AWS_DEFAULT_REGION`) |
| `--env <name>`, `--author <name>`, `--tag <key=value>` | Tags on created resources (`apply`; `import` accepts them but adds no tags; see [Tags](#tags)) |
| `--auto-approve` | Skip the confirmation prompt (`apply`, `destroy`) |
| `--skip-env-check` | Deploy even if a declared secret is not stored (`apply`) |
| `--permissions` | Also list the access each function gets, as a change from the state (`plan`, `apply`, `destroy`) |
| `--local-env <file>`, `--no-local-env` | Dotenv file that gets the variables the functions read (`generate`; default `local.env` beside the config), or leave it alone |
| `--allow-missing-env` | Generate even if the code reads variables nothing provides (`generate`) |
| `--skip-dns-check` | Deploy even if the DNS check finds a conflict or an undelegated zone (`apply`) |
| `--env-file <file>` | Dotenv file whose values `setup.ts` reads through `process.env` (`generate`; variables already in the shell win) |
| `--dns-server <ip>` | Resolver for the DNS check (`check-dns`, `apply`; default: the system's) |
| `--domain <cdn domain>` | Which CDN to invalidate when the app has several (`invalidate`) |
| `--arn <arn>`, `--all` | What `import` adopts (see [import.md](import.md)); with `dump-distributions`, `--all` means every distribution that has an alias |
| `--dir <dir>` | Where `dump-distributions` writes, relative to the current directory (default `.cloudgear/distributions`), and where `graph` writes (default: the current directory) |
| `--from-envfile <file>`, `--allow-unignored`, `--path <path>`, `--all` | Options of `secrets set` (see [secrets.md](secrets.md)) |
| `--write-policies <dir>` | Also write the IAM policies of imported functions' roles and bucket policies there as JSON (`import`) |
| `--state <url>` | Keep state in S3: `s3://<bucket>/<prefix>[?region=<region>]` (default `$CLOUDGEAR_STATE`, then `.cloudgear/state.json`; see [state.md](state.md)) |
| `--force` | Overwrite existing remote state (`state push`), or remove the lock (`state unlock`) |
| `--from <file>` | Push this state file instead of `.cloudgear/state.json` (`state push`) |
| `--allow-empty-remote` | Start from an empty remote state although a local one has entries (`apply`, `destroy`) |
| `--ignore-unsaved` | Go on although a `state.json.unsaved` file exists (`apply`, `destroy`) |
| `--no-build` | Do not run site build commands (`generate`) |
| `--build` | Build the Go artifact a Go setup names (`go build` for linux, zipped) before reading it (`generate`) |
| `--bundler <command>` | Bundle functions with this shell command instead of Bun; it gets `CLOUDGEAR_ENTRY` (the entry file) and `CLOUDGEAR_OUTFILE` (where it MUST write the ESM bundle) (`generate`) |
| `-h`, `--help` | Print the commands and options |
| `--version` | Print the version; it MUST be the only argument |

See [`examples/router-app`](../examples/router-app) for a complete app and [`examples/cdn-app`](../examples/cdn-app) for one with
domains and a CDN.

## `cloudgear plan` / `apply` / `destroy`

State lives in `.cloudgear/state.json` next to the config. `plan` compares
the config to state:

```
      = @aws.S3 myblob (dry: assumed to exist, not managed)
      + @aws.S3 cloudgear-example-archive
      + @aws.Lambda foo
      ~ @aws.Lambda getFoo (code, permissions)
```

Function updates are split into `code` (bundle hash), `config` (runtime,
memory, timeout, env) and `permissions`, and only the affected API calls are
made. Changing a physical name is a replace. `apply` asks for confirmation
(skip with `--auto-approve`), saves state after every step so a failure keeps
what succeeded, and writes `.cloudgear/endpoints.json` for the router.

### Permissions

`cloudgear plan --permissions` (also accepted by `apply` and `destroy`) prints, after the plan, the access each
function gets, as a change from what the state holds. A new function lists everything with `+`, a
removed one lists everything with `-`, an unchanged one lists its access without a mark, and a
changed grant shows `~` with the actions added (`+s3:PutObject`) or removed (`-s3:PutObject`).

```
Permissions (+ granted, - revoked):
  ~ @aws.Lambda getFoo
    ~ @aws.S3 assets under "img/": s3:GetObject, s3:ListBucket, s3:PutObject  [read, write, list] (+s3:PutObject)
    - @aws.S3 uploads: s3:PutObject  [write]
    + secret ssm /app/STRIPE_KEY as STRIPE_KEY
```

- A bucket line names the store, the key prefix the grant is limited to, the provider actions, and
  the intents those actions cover. A GCS bucket also lists the predefined role that `apply` will
  grant (`roles/storage.objectViewer on bucket assets under "img/"`). Secret bindings (with their
  region and KMS key), X-Ray tracing and the actions of policies declared with `Policy` are listed
  too. Entries for the same store and path are merged, as `apply` grants them together.
- A function replaced because its physical name changed shows `-/+`: the old grants as `-`, the new
  ones as `+`. A function that was only half applied is compared with the access it had before. An
  imported function's access is not managed, so it shows no change, and one that leaves the config
  is forgotten without revoking anything. A GCS permission no predefined role covers is shown as
  `! No GCS role covers ...` on its function (`apply` refuses it).
- The intents are what the analyzer infers from the calls on a store (`get`, `getText` and `getJson` read,
  `put` writes, `delete` deletes, `list` lists, `exists` reads and lists), and the schema declares
  the same operations. Each provider maps an intent to its own actions:

| Intent | `aws` (S3) | `gcp` (GCS) |
| --- | --- | --- |
| `read` | `s3:GetObject`, `s3:ListBucket` | `storage.objects.get` |
| `write` | `s3:PutObject` | `storage.objects.create` |
| `delete` | `s3:DeleteObject` | `storage.objects.delete` |
| `list` | `s3:ListBucket` | `storage.objects.list` |

- Only what the config describes is shown; nothing is read from the cloud. On GCS a `-` line is
  removed only if cloudgear granted it, since `apply` removes just the bindings it recorded. A function
  with no access shows `no permissions`.

If a deploy step fails part-way through creating a function, what that call
created is rolled back. Deleting a bucket that still has objects fails with a
message instead of emptying it.

On AWS each function gets an IAM role (`AWSLambdaBasicExecutionRole` plus an
inline policy with the inferred S3 permissions), a Lambda function and a
function URL with `AuthType: AWS_IAM`. Credentials come from the standard AWS
SDK chain.

### Tags

Every AWS resource `apply` creates (bucket, IAM role, function, schedule rule,
certificate, distribution, API and API domain) is tagged:

| Tag | Value |
| --- | --- |
| `cloudgear:managed-by` | `cloudgear` |
| `cloudgear:version` | the cloudgear version that created it |
| `cloudgear:project` | the config's project |
| `cloudgear:env` | `--env`, when given (for example `prod`) |
| `cloudgear:author` | `--author`, else `git config user.name`, else `$USER` |
| `cloudgear:resource` | the resource's logical name |

`--tag key=value` (repeatable) adds more; `cloudgear:` and `aws:` keys are
reserved. Values are sanitized to what AWS accepts. Tags are set when cloudgear
creates a resource: resources that already exist are not retagged, and a tag
change alone is not a planned change. Remove the resource or tag it yourself to
update it. A distribution's origin access control and edge function cannot be
tagged.

Tags need extra IAM permissions for the deploying principal: `s3:PutBucketTagging`,
`iam:TagRole`, `lambda:TagResource`, `events:TagResource`,
`acm:AddTagsToCertificate`, `cloudfront:TagResource`, and `apigateway:POST` on
`/tags/*`. A missing one fails the create (a bucket whose tagging fails is
deleted again). `cloudgear:author` holds a person's name, readable by anyone
who can list tags, and appears in billing exports; pass `--author ci` to
avoid that. A tag key is up to 128 characters of letters, digits, spaces and
`+ - = . _ : / @`, and a resource takes at most 50 tags.

`cloudgear:managed-by` is also how the AWS Lambda MCP server finds the
functions: `.mcp.json` runs `awslabs.lambda-tool-mcp-server` with
`FUNCTION_TAG_KEY=cloudgear:managed-by` and `FUNCTION_TAG_VALUE=cloudgear`, so
only cloudgear's functions become tools. It uses the AWS credentials and
`AWS_REGION` of the environment it starts in.

### Regions

The deploy region is the router's `region` option, else `--region`, else
`$AWS_REGION` or `$AWS_DEFAULT_REGION`. A `BlobStore` can pass its own
`region` (`new BlobStore("aws", "://data", { region: "eu-west-1" })`) to live
elsewhere; the CDN then reads it from that region. Both options MUST be string
literals, since `cloudgear generate` reads them. A bucket cannot move between
regions: changing `region` on an existing bucket fails the apply.

## Debugging

Set `CG_DEBUG=true` (also `1`, `yes`, `on`) to print debug lines on stderr,
each tagged `[cg:debug HH:MM:SS.mmm] scope: message {data}`; stdout is
unchanged and nothing is printed when it is unset. The variable is read on
every call, so it works for a local app and a deployed function alike. The Go CLI does not read it yet.

| Scope | What it logs |
| --- | --- |
| `dns`, `gandi`, `route53`, `vercel` | record operations (provider, zone, name, values) and the Gandi and Vercel status codes |
| `blob`, `cert`, `cdn` | store operations (key and size), certificate and CDN status lookups |
| `router`, `lambda` | route matching, authentication outcome, rate limiting, remote calls (host, signed or not, status) and the Lambda adapter's request, verification and response |

Values under keys that can hold secrets or large payloads are replaced with
`[redacted]`: authorization and cookie headers, tokens, credentials, signatures,
sessions, passwords, Lambda environment variables, code, IAM and bucket
policies, request bodies, generic `Value`/`Input`/`Payload` fields and caller
claims; long strings, arrays and nested objects are shortened. What is still
logged, so do not put secrets there: blob object keys, bucket names, URLs,
ARNs, DNS record names and values (public data), the concrete path of a request
that matched no route, and error messages up to 300 characters (parse errors
are reduced to `SyntaxError: invalid input`). A matched request is logged by
its route template, so path parameters stay out. To debug a deployed function,
give it the variable (`functionOptions: { "env.CG_DEBUG": "true" }`) and read
its CloudWatch logs; adding the debug package changes every function's bundle,
so the first `apply` after upgrading redeploys all functions.
