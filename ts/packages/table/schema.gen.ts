// Generated from proto/ by ts/scripts/gen-schema.ts; do not edit.

export const TABLE_PROVIDERS = ["aws"] as const;

export const TABLE_KEY_TYPES = ["string","number","binary"] as const;

export const TABLE_FIELDS = ["provider","name","partition_key","partition_key_type","sort_key","sort_key_type","ttl_attribute","region","allow_destroy"] as const;

export const TABLE_DEFAULTS = {
  partitionKeyType: "string",
  sortKeyType: "string",
} as const;
