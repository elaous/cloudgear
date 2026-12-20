import { BlobStore } from "@cloudgear/blob";

const inherited = new BlobStore("aws", "://nsinherited");
const instance = new BlobStore("aws", "://nsinstance");

class Base {
  read(key: string) {
    return inherited.get(key);
  }
}

export class Reader extends Base {}

class Writer {
  write(key: string) {
    return instance.put(key, "v");
  }
}

export const writer = new Writer();
