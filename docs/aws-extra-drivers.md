# AWS drivers for DynamoDB, SES, RDS and Route 53 zones

The Go CLI applies `@aws.DynamoDB`, `@aws.SES`, `@aws.RDS` and `@aws.Route53Zone` entries with the drivers in
`cli/internal/drivers/aws` (`dynamodb.go`, `ses.go`, `rds.go`, `route53zone.go`, registered in `extra_data.go`). No
TypeScript driver exists for these types, so this file is the specification: each choice below is a default the driver
MUST keep unless the config says otherwise. Everything was tested against fakes only.

Every driver MUST tag what it creates through the shared tagger, MUST wait through `clients.sleep` (which stops with the
context), and MUST return `apply.PartialError` with the outputs known so far when work is done and a later step fails,
including a wait that fails after the resource was created.

## Adoption

`Create` finds a resource that already has the physical name. It MUST take it over only when it carries the tags
`cloudgear:managed-by=cloudgear` and `cloudgear:project=<this project>`; otherwise it MUST refuse with an error that says
to run `cloudgear import`. This covers tables, hosted zones, mail identities, database instances and DB subnet groups.
`Update` works on resources already in state and does not check tags, so an imported resource stays manageable.

All four drivers implement `apply.Adopter` for `cloudgear import` (`extra_data_adopt.go`). `Adopt` MUST only read: it
returns nothing when the resource is missing (or a table or database is being deleted), and it MUST NOT check tags,
because an explicit import is the owner's decision. It returns the same outputs as `Create`, using the live state. When
the live resource matches the config, the recorded spec is the entry's spec without `allow_destroy`. When it differs,
the recorded spec holds only the physical name and a note says what `apply` will change, so the next plan shows the
difference.

- `@aws.DynamoDB` notes key differences (which `apply` refuses), billing mode, deletion protection and TTL.
- `@aws.RDS` notes engine, major version, VPC and security group differences (which `apply` refuses), class, deletion
  protection and a status other than `available`.
- `@aws.Route53Zone` adopts the first public zone of the name.
- `@aws.SES` notes missing Easy DKIM tokens, a different mail-from domain and, with a `dns_provider`, an identity not yet
  verified. It does not read DNS records.

## @aws.DynamoDB

Spec options: `partition_key`, `partition_key_type`, `sort_key`, `sort_key_type`, `ttl_attribute`, `allow_destroy`.
Physical name `<project>-<name>`.

- Billing MUST be on-demand (`PAY_PER_REQUEST`); an adopted provisioned table is switched to it.
- Key types default to string. Keys and their types MUST NOT change in place; an existing table with other keys is
  refused with an error that tells the user to migrate and use a new name.
- Deletion protection MUST be on unless `allow_destroy` is `true`. `Protect` refuses a delete without `allow_destroy`;
  with it, `Delete` drops the protection, deletes the table and waits until it is gone.
- `ttl_attribute` enables TTL on that attribute. Removing it disables TTL. AWS allows one TTL change per hour, so the
  driver MUST NOT switch an enabled TTL to another attribute: it refuses and says to remove the attribute, apply, and
  declare the new one an hour later. A TTL failure after the table exists is a `PartialError`.
- Encryption uses the AWS-owned key and the table class is standard. Point-in-time recovery is off.
- Outputs: `arn`, `name`.

## @aws.Route53Zone

The entry is a generic resource spec (`physical_name`, `region`, `options`); the zone name is the physical name. The
option schema has no keys for this type.

- The zone MUST be public: the record driver in `drivers/dns/route53.go` only finds public zones.
- A public zone of that name is adopted only if cloudgear tagged it (see Adoption), and the first one wins, as in the
  record driver. Otherwise the zone is created with a random caller reference, then tagged; a tagging failure is a
  `PartialError` carrying `zone_id`.
- The log line after creation MUST name the delegation name servers; delegating at the registrar stays manual.
- `Protect` MUST refuse a delete while the zone holds records other than the apex NS and SOA, naming up to five of
  them; `Delete` repeats the check. A lookup that fails inside `Protect` leaves the decision to `Delete`.
- Outputs: `zone_id`, `name_servers` (comma separated).

## @aws.SES

Spec: `domain`, `region`, `from`, `mail_from_subdomain`, `dmarc_policy`, `configuration_set`, `dns_provider`,
`dns_zone`, `dns_token`. Physical name is the domain.

- The identity MUST be a domain identity with Easy DKIM, RSA 2048. An identity without Easy DKIM tokens is refused.
- Records are written through the entry's DNS driver, only when missing or different: three DKIM CNAMEs; with
  `mail_from_subdomain`, the mail-from domain on SES plus an MX to `feedback-smtp.<region>.amazonses.com` and an SPF TXT;
  with `dmarc_policy`, `_dmarc.<domain>` set to `v=DMARC1; p=<policy>`. TTL is 300.
- With no `dns_provider` the driver MUST NOT write records and MUST NOT wait for verification: it logs that the records
  are to be added by hand and returns status `pending`.
- Otherwise the driver waits up to 15 minutes for verified sending and DKIM `SUCCESS`; a `FAILED` DKIM stops it at once.
  A wait that runs out is a `PartialError` (status `pending`), so the next apply resumes.
- `Delete` removes only records whose value still matches what the driver wrote, then deletes the identity.
- `from` is not used by the driver. `configuration_set` is not created, attached or checked.
- The account stays in the SES sandbox until AWS grants production access; the driver MUST NOT request it.
- Outputs: `identity`, `region`, `dkim_tokens`, `mail_from_domain`, `status` (`pending` or `verified`).

## @aws.RDS

Spec options: `pg_version`, `size`, network (`vpc`, `subnets`, `security_groups`), `allow_destroy`. Physical name is the
instance identifier. The network defaults to the default VPC, resolved as for caches.

| Choice | Value |
| --- | --- |
| Engine | `postgres`; version is `pg_version` (major) or `16` |
| Class | `size`: `micro` is `db.t4g.micro` (default), `small` is `db.t4g.small`, `medium` is `db.t4g.medium` |
| Storage | `gp3`, 20 GiB, encrypted, autoscaling to 100 GiB |
| Availability | single AZ, not publicly accessible, security groups from the network |
| Backups | 7 days retention, tags copied to snapshots |
| Credentials | master user `cloudgear`, password managed by RDS in Secrets Manager |
| Deletion protection | on unless `allow_destroy` is `true` |

- A DB subnet group named after the instance is created first and removed again if the instance cannot be created.
- `Update` MAY change `size` and deletion protection in place (applied immediately) and waits until the change has
  started and finished. It MUST NOT change the engine, the major version or the network. The network check compares the
  live VPC and security groups with the resolved ones, so it also catches an adopted instance. A declared `pg_version`
  other than the live major is refused; without one, any live version is kept.
- `Protect` refuses a delete without `allow_destroy`; `allow_destroy` only lifts deletion protection. `Delete` always
  takes a final snapshot named `<id>-final-<UTC time>`, keeps automated backups, waits until the instance is gone, then
  removes the subnet group. If the delete call fails after the protection was dropped, the protection is restored. A
  subnet group that stays in use for five minutes is left in place with a log line.
- Outputs: `id`, `arn`, `endpoint`, `host`, `port`, `engine_version`, `master_secret_arn`, and the live `vpc_id`,
  `subnet_ids`, `security_group_ids`.

## Function access

A function gets access to a resource through a `permission` on it in the config. The planner turns it into the entry's
`permissions` and the Lambda driver turns that into IAM and network rules.

| Resource | Granted |
| --- | --- |
| `@aws.DynamoDB` | the planned `dynamodb:*` actions on `arn:aws:dynamodb:<region>:<account>:table/<name>` |
| `@aws.SES` | the planned actions on `arn:aws:ses:<mailer region>:<account>:identity/<domain>`; the planner copies the mailer's region into the permission |
| `@aws.RDS` | `secretsmanager:GetSecretValue` on `master_secret_arn`, and a TCP rule on the database port |

For `@aws.RDS` the permission MUST list only `secretsmanager:GetSecretValue`; any other action is refused. The planner
adds, unless the function sets them itself, the variables `CLOUDGEAR_DB_<NAME>_HOST`, `CLOUDGEAR_DB_<NAME>_PORT` and
`CLOUDGEAR_DB_<NAME>_SECRET_ARN`, where `<NAME>` is the database name without `db.`, upper-cased, with every character
other than a letter or digit turned into `_`. They are output references, so the function is applied after the database
and applied again when its host, port or secret change.

The Lambda driver authorizes ingress on each security group of the database from each security group of the function,
on the database port only. The function MUST run in a VPC (its `vpc` option); otherwise applying it fails. Rules are not
revoked when the permission is removed or the function is deleted.

## Open questions

These are not decided by the spec or the runtime packages; the driver does the narrowest thing and the owner SHOULD
decide.

1. Route 53: the option schema has no `allow_destroy` for `@aws.Route53Zone`. Records cloudgear itself wrote (for
   example a certificate validation CNAME that the certificate driver leaves behind) block zone deletion until removed.
2. SES: should `configuration_set` be created by cloudgear, attached as the identity default, or only referenced? Sending
   with a configuration set needs IAM on the set as well; the planned permission names only the identity.
3. SES: should omitting `mail_from_subdomain` clear a mail-from domain set elsewhere? The driver leaves it alone.
4. The analyzer does not emit `db.*` permissions yet, so database access exists in the planner and drivers but a function
   gets it only from a hand-written config permission.
5. RDS: storage size, autoscaling limit, backup retention, multi-AZ, initial database name and master user are not
   declarable. The values above are defaults, not requests.
6. Database ingress rules are never revoked.
7. Route 53 and SES use the `aws` partition; GovCloud and China are not handled.
8. Route 53 returns a record name with each byte outside `a-z`, `0-9`, `-`, `_` and `.` as a three-digit octal escape, such as `\100` for `@`.
   The DNS drivers decode only the wildcard escape `\052`, so a record whose name holds any other escape is not matched by name and `get`, `upsert` and `remove` do not see it. This holds for the CLI, Go, TypeScript and Python drivers.
