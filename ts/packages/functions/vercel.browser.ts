export type VercelRequestQuery = Record<string, string | string[]>;

export interface VercelRequestInit {
  method: string;
  url: string;
  headers: Record<string, string>;
  query: VercelRequestQuery;
  body: unknown;
  raw?: Uint8Array;
}

export class VercelRequest {
  constructor(init: VercelRequestInit) {
    Object.assign(this, init);
  }
}

export class VercelResponse {}
