export class Base {
  go() {
    return process.env.SUPER_V;
  }
  static st() {
    return process.env.STATIC_V;
  }
  field = process.env.FIELD_V;
}
