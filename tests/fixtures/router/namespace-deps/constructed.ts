import { BlobStore } from "@cloudgear/blob";

const built = new BlobStore("aws", "://nsbuilt");

class Base {
  constructor() {
    void built.get("k");
  }
}

export class Child extends Base {}
