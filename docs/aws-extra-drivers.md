# AWS drivers for DynamoDB, SES, RDS and Route 53 zones

The Go CLI applies `@aws.DynamoDB`, `@aws.SES`, `@aws.RDS` and `@aws.Route53Zone` entries with the drivers in
`cli/internal/drivers/aws` (`dynamodb.go`, `ses.go`, `rds.go`, `route53zone.go`, registered in `extra_data.go`). No
TypeScript driver exists for these types, so this file is the specification: each choice below is a default the driver
MUST keep unless the config says otherwise. Everything was tested against fakes only.

Every driver MUST tag what it creates through the shared tagger, MUST wait through `clients.sleep` (which stops with the
context), and MUST return `apply.PartialError` with the outputs known so far when work is done and a later step fails.
`Create` and `Update` are the same idempotent convergence: a resource that already exists under the physical name is
adopted. The `apply.Adopter` interface is not on main, so there is no `Adopt` method yet.

## @aws.DynamoDB

Spec options: `partition_key`, `partition_key_type`, `sort_key`, `sort_key_type`, `ttl_attribute`, `allow_destroy`.
Physical name `<project>-<name>`.

- Billing MUST be on-demand (`PAY_PER_REQUEST`); an adopted provisioned table is switched to it.
- Key types default to string. Keys and their types MUST NOT change in place; an existing table with other keys is
  refused with an error that tells the user to migrate and use a new name.
- Deletion protection MUST be on unless `allow_destroy` is `true`. `Protect` refuses a delete without `allow_destroy`;
  with it, `Delete` drops the protection, deletes the table and waits until it is gone.
- `ttl_attribute` enables TTL on that attribute. Removing it SHOULD disable TTL. Changing it disables, waits, then
  enables; a failure after the table exists is a `PartialError` carrying `arn` and `name`.
- Encryption uses the AWS-owned key and the table class is standard. Point-in-time recovery is off.
- Outputs: `arn`, `name`.

## @aws.Route53Zone

Spec: `zone` only. Physical name is the zone name.

- The zone MUST be public: the record driver in `drivers/dns/route53.go` only finds public zones.
- An existing public zone of that name is adopted (the first one, as the record driver picks). Otherwise the zone is
  created with a random caller reference, then tagged; a tagging failure is a `PartialError` carrying `zone_id`.
- The log line after creation MUST name the delegation name servers; delegating at the registrar stays manual.
- `Delete` MUST refuse while the zone holds records other than the apex NS and SOA, naming up to five of them. The spec
  has no `allow_destroy` (see the open questions), so this check is the protection.
- Outputs: `zone_id`, `name_servers` (comma separated).

## @aws.SES

Spec: `domain`, `region`, `from`, `mail_from_subdomain`, `dmarc_policy`, `configuration_set`, `dns_provider`,
`dns_zone`, `dns_token`. Physical name is the domain.

- The identity MUST be a domain identity with Easy DKIM, RSA 2048. An identity without Easy DKIM tokens is refused.
- Records written through the entry's DNS driver, only when missing or different: three DKIM CNAMEs; with
  `mail_from_subdomain`, the mail-from domain on SES plus an MX to `feedback-smtp.<region>.amazonses.com` and an SPF TXT;
  with `dmarc_policy`, `_dmarc.<domain>` set to `v=DMARC1; p=<policy>`. TTL is 300.
- With no `dns_provider` the driver MUST NOT write records and SHOULD log that they are to be added by hand.
- The driver waits up to 15 minutes for verified sending and DKIM `SUCCESS`; a `FAILED` DKIM stops it at once. A wait that
  runs out is a `PartialError` (status `pending`), so the next apply resumes without recreating anything.
- `Delete` removes only records whose value still matches what the driver wrote, then deletes the identity.
- `from` is not used by the driver. `configuration_set` is not created, attached or checked.
- The account stays in the SES sandbox until AWS grants production access; the driver MUST NOT request it.
- Outputs: `identity`, `region`, `dkim_tokens`, `mail_from_domain`, `status` (`pending` or `verified`).
- Functions that send get `ses:SendEmail` on `arn:aws:ses:<region>:<account>:identity/<domain>`, and functions that use a
  table get the planned `dynamodb:*` actions on `arn:aws:dynamodb:<region>:<account>:table/<name>` (`policy.go`).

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
- `Update` MAY change `size` and deletion protection in place (applied immediately). It MUST NOT change the network, the
  engine or the major version; it refuses and tells the user to migrate. A declared `pg_version` other than the live
  major is refused; without one, any live version is kept.
- `Protect` refuses a delete without `allow_destroy`. `Delete` drops the protection, deletes with a final snapshot named
  `<id>-final-<UTC time>`, keeps automated backups, waits until the instance is gone, then removes the subnet group.
- Outputs: `id`, `arn`, `endpoint`, `host`, `port`, `engine_version`, `master_secret_arn`, `vpc_id`, `subnet_ids`,
  `security_group_ids`.

## Open questions

These are not decided by the spec or the runtime packages; the driver does the narrowest thing and the owner SHOULD
decide.

1. Route 53: the option schema has no `allow_destroy` for `@aws.Route53Zone`. Records cloudgear itself wrote (for
   example a certificate validation CNAME that the certificate driver leaves behind) block zone deletion until removed.
2. SES: should `configuration_set` be created by cloudgear, attached as the identity default, or only referenced? Sending
   with a configuration set needs IAM on the set as well; the planned permission names only the identity.
3. SES: should omitting `mail_from_subdomain` clear a mail-from domain set elsewhere? The driver leaves it alone.
4. RDS: nothing hands a function the endpoint, the master secret or a security group rule; no `db.*` permission or
   environment variable is planned, so a function cannot reach the database yet.
5. RDS: storage size, autoscaling limit, backup retention, multi-AZ, initial database name and the master user are not
   declarable. The values above are defaults, not requests.
6. RDS: should `allow_destroy` also skip the final snapshot?
7. DynamoDB: should point-in-time recovery be on by default? It costs per GB.
8. Route 53 and SES use the `aws` partition; GovCloud and China are not handled.
