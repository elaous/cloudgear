# Importing existing resources

`cloudgear import` adopts things that already exist in the cloud into state, so
`apply` does not try to create them again:

```sh
cloudgear import web.example.com                   # a bucket from the config's resources
cloudgear import api-items                         # a function, by name
cloudgear import @aws.Certificate www.example.com  # when several things share a name
cloudgear import --all                             # everything planned that already exists
```

- The ARN says what kind of thing it is, so the type is not needed:
  `cloudgear import --arn arn:aws:acm:...` finds the certificate it describes and
  adopts the config entry for its domain (a distribution, by the domains it
  answers to; a function or rule, by name; a bucket, by its physical name, else its
  config name). With a name, the
  ARN picks the right one of several that share it: `cloudgear import
  www.example.com --arn arn:aws:acm:...` is the certificate, not the
  distribution. A type that disagrees with the ARN is an error. If no entry fits,
  each reason is listed and nothing is recorded; when the ARN fits several
  entries (a distribution with two aliases that both have a CDN entry), none is
  recorded and you are asked to say which. An object ARN is not a bucket ARN. A
  bucket is recorded without a lookup in the cloud, as before.
- `--arn <arn>` says exactly which one to adopt when the name is not enough, for
  example two certificates for a domain: `cloudgear import @aws.Certificate
  www.example.com --arn arn:aws:acm:us-east-1:...:certificate/...`. Accepted
  ARNs (any partition: `aws`, `aws-cn`, `aws-us-gov`): an ACM certificate (its domain must be the config's, it must be in the
  certificate's region, and issued or waiting for validation), a CloudFront
  distribution (it must answer to the config's domain), a Lambda function (the
  function's own ARN, not a version or alias, in the functions' region) and an
  EventBridge rule on the default bus (their names must be the ones the config
  deploys), and an S3
  bucket (`arn:aws:s3:::name`, also as the second argument:
  `cloudgear import web.example.com arn:aws:s3:::web.example.com`). Without
  `--all`, one thing at a time.
- A bucket is only recorded (optionally under another physical name:
  `cloudgear import myblob my-existing-bucket`). Imported buckets are never
  created, changed or deleted (`destroy` only forgets them), and functions that
  use them get that physical name in their env and IAM policy. A name that is
  also a bucket's takes the bucket; use `<type> <name>` for the others.
- Functions (found by their name), ACM certificates (by domain, in the
  certificate's region; an issued one wins over a pending one), CloudFront
  distributions (by alias hostname) and schedule rules (by name) are looked up
  in AWS and their ARNs, role, URL and ids recorded. They are managed from then
  on: the next `cloudgear plan` shows them as updates (except an issued
  certificate, or a distribution that serves a bucket, that already matches the config,
  which have nothing to update), and
  `apply` brings them in line with the config without creating them again. `destroy` deletes them,
  except a function's IAM role when cloudgear did not create it (an imported
  function may use a shared one); the inline policy cloudgear adds to that
  role is removed.
- `import` compares an imported bucket distribution with what `apply` would build
  (aliases, certificate, origins, behaviors and their policies, root object, price
  class, web ACL, logging, custom errors, geo restriction, IPv6; not the comment or
  the HTTP version). If they match, it is recorded as up to date and `plan` shows no
  change; the access control the console made for the bucket origin is reused instead
  of a new one, and `destroy` leaves it in place. Otherwise it plans as an update, which
  `apply` runs in place. It is matched only when its certificate is already in state
  (import `--all`, or the certificate first), the bucket origin uses an access control,
  and it has no other origins; the router's distribution is always an update. A match
  does not check the DNS record or the bucket policy; the next change does.
- Every other origin of an imported distribution (all but the bucket's own and
  cloudgear's, with the path behaviors that reach them, if any) is kept without anything in the TypeScript setup.
  `import` writes them into `cloudgear.prototxt` as `attached` blocks of that
  CDN (CloudFront's own JSON for each origin and for the path behaviors that
  reach it), and `generate` carries them over when it rewrites the file. They are
  added to the distribution after cloudgear's own origins and path behaviors, so
  their path patterns MUST differ from cloudgear's, and their ids MUST NOT start
  with `cloudgear-site` or `cloudgear-fn-`. Delete an `attached` block to drop
  that origin. A distribution that was imported before this existed is not read
  again; remove it from `.cloudgear/state.json` and import it again to pick them
  up. The default behavior itself is still rebuilt, so an origin only it used is
  kept but unused. Behaviors that send requests to functions redirect `http` to
  `https` when they only read (GET, HEAD), and refuse `http` when they accept writes.
- An existing distribution's web ACL (the `CreatedByCloudFront-...` one the console
  adds, or your own) is kept with `webAcl: true` on the CDN, for
  example `new CDN("aws", cert, { bucket, webAcl: true })`; the CDN that serves
  the router takes it too (`options: { web_acl: true }` means the same). `apply` then leaves
  whatever ACL the distribution has (a WAFv2 ACL or a WAF Classic one) in place,
  and `import` says which one it keeps. To name one instead, give its WAFv2 web ACL
  ARN in `us-east-1` (the `aws` partition only): `webAcl: "arn:aws:wafv2:..."`;
  that ACL is attached on create as well as on update. Without the option `apply`
  detaches the ACL, and removing the option detaches it too. `true` on a
  distribution without an ACL attaches nothing, and `apply` logs a warning. cloudgear does not create or change web ACLs; the
  ACL MUST be in the account the distribution is in, and associating it may need
  `wafv2:GetWebACL` and `wafv2:AssociateWebACL` (and `wafv2:DisassociateWebACL` to
  detach) next to the CloudFront permissions; an ACL the credentials cannot use
  fails `apply` with AWS's error.
- `cloudgear dump-distributions [domain...]` writes each distribution's live CloudFront
  config as JSON, found by alias (default: the CDNs in the config; `--all`: every
  distribution that has an alias, once each), to `.cloudgear/distributions/<domain>.json`.
  It only reads, and needs `cloudfront:ListDistributions`, `cloudfront:GetDistribution`
  and `cloudfront:GetDistributionConfig`. A named domain with no distribution is a warning
  and a non-zero exit. The values of custom origin headers are replaced by `<redacted>`;
  the rest is as CloudFront returns it (ARNs, account ids, the free-text comment), so
  check it before sharing. `.cloudgear/` SHOULD be git-ignored, and so MUST any other
  `--dir`.
- **Read the warnings.** `apply` rebuilds an imported distribution's config from
  yours, so `import` lists what it would drop: a web ACL, access logging,
  custom error responses, a geo restriction, path behaviors and origins that are
  not in the config, a non-default price class, a default root object other than `index.html` (a CDN that serves a bucket; keep an empty one with `options: { default_root_object: "" }`). An imported function's code is
  replaced by the bundle, its handler becomes `index.handler`, and its
  environment variables that are not in the config are removed. `import` only
  warns; look at `cloudgear plan` and your console before `apply`. A Route 53
  alias record for the hostname is not seen by the DNS check (only CNAMEs are).
  Tags are not added to imported things until they are recreated, and a
  container-image function cannot be imported.
- An imported certificate that is already issued needs nothing: `apply` reads its
  status and leaves it alone, without touching DNS. One still waiting for
  validation is validated as before (the CNAME is written and polled).
- The certificate search covers every key type and takes the issued one that
  expires last; an IMPORTED certificate is used as it is, without waiting for DNS
  validation. Reserved concurrency and the URL's auth type are read from the
  function, so the plan changes only what differs.
- Functions imported with a role of their own keep a policy named
  `cloudgear-<function>` on it, so several functions on one role do not
  overwrite each other, and `destroy` removes only that policy and not the role.
- `import --all` records everything it finds even when one lookup fails, then
  lists the failures and exits 1. `destroy` before the first `apply` deletes an
  imported distribution without removing its DNS record or bucket-policy
  statement, which `apply` records; run `apply` first.
- With `--write-policies <dir>` an imported bucket's policy goes to
  `<dir>/buckets/<bucket>/policy.json` (a bucket without one is noted; a policy the
  credentials cannot read is a warning, not a failure; it needs `s3:GetBucketPolicy`).
  cloudgear adds only its own statement for a CDN to that policy; the rest is left as it is.
- `--write-policies <dir>` also writes the IAM policies of an imported function's
  role as JSON files, so what the function may do is in the repository and in
  review: `<dir>/<role>/inline-<policy>.json` for each inline policy,
  `<dir>/<role>/managed-<policy>.json` for each customer-managed policy attached,
  and `<dir>/<role>/index.json` listing both and the AWS-managed policies
  attached by ARN. The policies cloudgear itself writes (`cloudgear`,
  `cloudgear-<function>`, on the role cloudgear made) are skipped. A role's
  permissions boundary and trust policy are not exported, so the files can
  show more than the function may do. Export can be run again for a function
  that is already imported; files are checked together before any is written,
  and each says whether it was written, overwritten or unchanged (the directory
  is not cleaned of policies since removed from the role). If IAM refuses a read,
  the function is still imported and a warning says why. It only reads: cloudgear does not manage
  these policies, and the function keeps them. It needs `iam:ListRolePolicies`,
  `iam:GetRolePolicy`, `iam:ListAttachedRolePolicies`, `iam:GetPolicy` and
  `iam:GetPolicyVersion`. Files are written only under `<dir>`, and policies can
  name resources and accounts, so review them before committing.
- With `--all`, whatever is not found is left for `apply` to create. A thing
  that has no import yet (API Gateway domains, event buses and rules) is skipped.
- Import changes only the state file. It needs read access to the service it
  looks in (`lambda:GetFunction`, `acm:ListCertificates`,
  `cloudfront:ListDistributions`, `events:DescribeRule`, `s3:ListBucket`), and
  your credentials, like `apply`.
- A function that had its own role keeps it, and `apply` adds the inline policy
  cloudgear manages to that role; check the role's other policies first.
