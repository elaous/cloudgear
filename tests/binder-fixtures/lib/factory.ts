export class S {
  go() {
    return process.env.S_GO;
  }
  static st() {
    return process.env.S_ST;
  }
}

export function make() {
  return new S();
}

export async function makeAsync(): Promise<S> {
  return new S();
}

export function many(): S[] {
  return [new S()];
}
