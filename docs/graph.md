# Resource graph across apps

`cloudgear graph` joins several apps into one graph. It reads only files on disk, so it needs no cloud account.

```sh
(cd uploads && cloudgear generate main.ts)
(cd reports && cloudgear generate main.ts)
cloudgear graph uploads reports   # cloudgear.map.json, .svg and .html
```

An app is named by its directory, its config file or its resources file. Each app MUST have its own project name
(`generate --project <name>`). [`examples/linked-apps`](../examples/linked-apps) holds the two apps above.

## Output

| File | Content |
| --- | --- |
| `cloudgear.map.json` | Every resource and link, and any notes |
| `cloudgear.map.svg` | One drawing; a resource several apps use has a thick border |
| `cloudgear.map.html` | The same drawing, with a filter that shows one app and what it links to |

The drawings leave out certificates and DNS zones; the JSON lists them.

## What is joined

Apps share a resource when they name the same physical thing:

- A bucket, by provider and name. Mark the app that does not create it with `// cloudgear: dry`.
- A table, event bus or other resource, by provider, region and physical name. Cloudgear prefixes a table's or a
  bus's physical name with the project, so two apps that each declare `orders` stay apart. The default bus is shared.
- A secret, by service, region and full path. A secret with no region takes its app's.
- A certificate belongs to its own app, even when two apps name one domain.
- A Neon database, by name.
- An API or CDN domain.

An app with no `region` takes `--region`, `$AWS_REGION` or `$AWS_DEFAULT_REGION`. The command assumes that all
apps deploy to one account.

## How a link is known

| `via` | Meaning |
| --- | --- |
| `code` | The analyzer found the access in the function's code |
| `configuration` | The setup declares it: a route, schedule, event trigger, CDN, certificate or secret binding |
| `permission` | Allowed, but not every access was counted as a call: a grant, a policy, or a store passed around in code |
| `setting` | A `functionOptions` `env.NAME` value, or a CDN origin, names the other side |

A setting links two apps when it holds the other's API or CDN domain, a supported ARN, or an `s3://` or `gs://`
bucket. Policies and settings are matched for ARNs of S3 buckets, DynamoDB tables, event buses and Lambda
functions. A wildcard bucket, table, bus or function name, and a `NotResource` statement, draw no links and appear as
notes.

The analyzer does not trace HTTP calls between apps, and a function URL without a custom domain is not known
before `apply`, so neither links apps.

## The resources file

`generate` writes `cloudgear.resources.json` beside the config. It has a `version` (now 1), the app's name,
`resources`, `links` and `refs`, the names its policies and settings hold that another app may own. Of a setting, only
the host, bucket or ARN is kept, never a password or path of a URL. `graph` fills
each `${NAME}` from the environment, as `plan` does, so a referenced variable MUST be set.
`cloudgear.graph.json` keeps holding only call counts.
