// Generated from proto/ by ts/scripts/gen-schema.ts; do not edit.

export const MAILER_PROVIDERS = ["aws"] as const;

export const DMARC_POLICIES = ["none","quarantine","reject"] as const;

export const MAILER_FIELDS = ["provider","name","dns","from","region","mail_from_subdomain","dmarc_policy","configuration_set","options"] as const;
