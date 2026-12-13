import { describe, expect, test } from "bun:test";
import { assertS3BucketName, BlobStore, normalizeBlobPath, parseBlobUri, type BlobProvider } from "../packages/blob";
import { MemoryBlobDriver } from "../packages/blob/drivers/memory";
import cases from "../../tests/conformance/blob.json";

describe("blob conformance", () => {
  test("parseBlobUri", () => {
    expect(cases.parseBlobUri.length).toBeGreaterThan(0);
    for (const c of cases.parseBlobUri) {
      const provider = c.provider as BlobProvider;
      if ("error" in c) expect(() => parseBlobUri(provider, c.in)).toThrow(c.error);
      else expect(parseBlobUri(provider, c.in)).toBe(c.out);
    }
  });
  test("assertS3BucketName", () => {
    expect(cases.assertS3BucketName.length).toBeGreaterThan(0);
    for (const c of cases.assertS3BucketName) {
      if ("error" in c) expect(() => assertS3BucketName(c.in)).toThrow(c.error);
      else expect(() => assertS3BucketName(c.in)).not.toThrow();
    }
  });
  test("normalizeBlobPath", () => {
    expect(cases.normalizeBlobPath.length).toBeGreaterThan(0);
    for (const c of cases.normalizeBlobPath) {
      if ("error" in c) expect(() => normalizeBlobPath(c.in)).toThrow(c.error);
      else expect(normalizeBlobPath(c.in)).toBe(c.out);
    }
  });
  test("getText", async () => {
    expect(cases.getText.length).toBeGreaterThan(0);
    for (const c of cases.getText) {
      const store = new BlobStore("aws", "://text", { driver: new MemoryBlobDriver() });
      await store.put("k", Buffer.from(c.inBase64, "base64"));
      expect(await store.getText("k"), c.inBase64).toBe(c.out);
    }
  });
});
