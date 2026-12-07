export type DatabaseProvider = "neon" | "aws";

export const DATABASE_PROVIDERS: readonly DatabaseProvider[] = ["neon", "aws"];
export const DATABASE_SIZES = ["micro", "small", "medium"] as const;
export type DatabaseSize = (typeof DATABASE_SIZES)[number];

export const POSTGRES_VERSIONS = [14, 15, 16, 17] as const;
export type PostgresVersion = (typeof POSTGRES_VERSIONS)[number];

export interface DatabaseOptions {
  // Neon only: a region id such as "aws-us-east-1"; omit to keep the project's region.
  region?: string;
  postgres?: PostgresVersion;
  // aws only (RDS for PostgreSQL): one db.t4g instance, default "micro".
  size?: DatabaseSize;
  // aws only: a Network (see @cloudgear/network); omit it for the default VPC.
  network?: { readonly provider: string };
  // Without it, `cloudgear destroy` refuses to delete the database.
  allowDestroy?: boolean;
}

const RDS_NAME = /^(?=.{1,40}$)[a-z][a-z0-9]*(-[a-z0-9]+)*$/;
const PROJECT_NAME = /^[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}[A-Za-z0-9]$|^[A-Za-z0-9]$/;
const REGION_ID = /^(aws|azure)-[a-z0-9]+(-[a-z0-9]+)+$/;

export function assertDatabaseName(name: string): void {
  if (!PROJECT_NAME.test(name)) throw new Error(`Invalid database name "${name}"; use 1-64 letters, digits, spaces, ".", "_" or "-"`);
}

export function assertRegionId(region: string): void {
  if (!REGION_ID.test(region)) throw new Error(`Invalid Neon region "${region}"; expected an id such as "aws-us-east-1"`);
}

// Constructing does nothing; `cloudgear apply` creates or adopts the database.
export class Database {
  constructor(
    readonly provider: DatabaseProvider,
    readonly name: string,
    readonly options: DatabaseOptions = {},
  ) {
    if (!DATABASE_PROVIDERS.includes(provider)) throw new Error(`Database provider "${provider}" is not supported yet (supported: ${DATABASE_PROVIDERS.join(", ")})`);
    if (provider === "aws") {
      if (!RDS_NAME.test(name)) throw new Error(`Invalid database name "${name}"; start with a lower case letter and use up to 40 lower case letters, digits or single "-"`);
      if (options.region !== undefined) throw new Error(`The region option is for neon databases; an aws database uses the router's region`);
    } else {
      assertDatabaseName(name);
      if (options.size !== undefined || options.network !== undefined) throw new Error(`The size and network options are for aws databases, not "${provider}"`);
    }
    if (options.region !== undefined) assertRegionId(options.region);
    if (options.size !== undefined && !DATABASE_SIZES.includes(options.size)) throw new Error(`Unsupported database size "${options.size}" (supported: ${DATABASE_SIZES.join(", ")})`);
    if (options.postgres !== undefined && !POSTGRES_VERSIONS.includes(options.postgres)) {
      throw new Error(`Unsupported Postgres version ${options.postgres} (supported: ${POSTGRES_VERSIONS.join(", ")})`);
    }
  }
}
