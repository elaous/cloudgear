import { Base } from "./base";

export class Sub extends Base {
  go() {
    return super.go();
  }
  own() {
    return 1;
  }
}

export class Plain extends Base {}
