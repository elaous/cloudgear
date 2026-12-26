const optional = [
  "CACHE_MAX_ITEMS",
  "PUBLIC_ORIGIN",
  "RATE_LIMIT_REQUESTS",
  "RATE_LIMIT_WINDOW_SECONDS",
  "PAGE_TOKEN_KEY",
  "ADMIN_EMAIL",
  "DEFAULT_LOCALE",
  "MAIL_SENDER",
  "SEARCH_INDEX_NAME",
  "TRACING_ENDPOINT",
];

export default async function handler() {
  return {
    ok: process.env.DB_CONNECTION_STRING,
    optional: [
      process.env.CACHE_MAX_ITEMS ?? "",
      process.env.PUBLIC_ORIGIN ?? "",
      process.env.RATE_LIMIT_REQUESTS ?? "",
      process.env.RATE_LIMIT_WINDOW_SECONDS ?? "",
      process.env.PAGE_TOKEN_KEY ?? "",
      process.env.ADMIN_EMAIL ?? "",
      process.env.DEFAULT_LOCALE ?? "",
      process.env.MAIL_SENDER ?? "",
      process.env.SEARCH_INDEX_NAME ?? "",
      process.env.TRACING_ENDPOINT ?? "",
    ].length + optional.length,
  };
}
