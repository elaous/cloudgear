import { test } from "@playwright/test";

declare module "@playwright/test" {
  interface Page {
    ready(): Promise<void>;
  }
}

export { test };
