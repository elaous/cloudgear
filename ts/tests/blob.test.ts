import { afterEach, describe, expect, test } from "bun:test";
import {
  BLOB_OPERATIONS,
  BlobStore,
  grant,
  normalizeBlobPath,
  registerBlobDriver,
  parseBlobUri,
  type BlobDriver,
} from "@cloudgear/blob";
import { MemoryBlobDriver } from "@cloudgear/blob/drivers/memory";
import { S3BlobDriver } from "@cloudgear/blob/drivers/s3";

describe("parseBlobUri", () => {
  test("accepts a bare or provider-matching scheme", () => {
    expect(parseBlobUri("aws", "://myblob")).toBe("myblob");
    expect(parseBlobUri("aws", "s3://myblob")).toBe("myblob");
    expect(parseBlobUri("gcp", "gs://bucket")).toBe("bucket");
    expect(parseBlobUri("azure", "az://container")).toBe("container");
  });

  test("rejects a scheme from another provider and malformed URIs", () => {
    expect(() => parseBlobUri("aws", "gs://bucket")).toThrow(/expects "s3"/);
    expect(() => parseBlobUri("aws", "myblob")).toThrow(/Invalid blob URI/);
    expect(() => parseBlobUri("aws", "://a/b")).toThrow(/Invalid blob URI/);
  });

  test.each(["s3://*", "s3://prod-*", "s3://a?b", "s3://Upper", "s3://ab", "s3://-lead"])("rejects the aws bucket name in %s", (uri) => {
    expect(() => parseBlobUri("aws", uri)).toThrow(/Invalid S3 bucket name/);
  });
});

describe("BlobStore", () => {
  test("round-trips text, JSON and bytes through any driver", async () => {
    const store = new BlobStore("aws", "://test", { driver: new MemoryBlobDriver() });
    await store.put("a.txt", "hello");
    await store.put("b.json", { n: 1 });
    await store.put("c.bin", new Uint8Array([1, 2]));

    expect(await store.getText("a.txt")).toBe("hello");
    expect(await store.getJson<{ n: number }>("b.json")).toEqual({ n: 1 });
    expect(await store.get("c.bin")).toEqual(new Uint8Array([1, 2]));
    expect(await store.get("missing")).toBeNull();
    expect(await store.getText("missing")).toBeNull();
    expect(await store.getJson("missing")).toBeNull();
    expect(await store.exists("a.txt")).toBe(true);
    expect(await store.list()).toEqual(["a.txt", "b.json", "c.bin"]);
    expect(await store.list("b")).toEqual(["b.json"]);

    await store.delete("a.txt");
    expect(await store.exists("a.txt")).toBe(false);
  });

  test("sets a default content type per payload kind and honours an override", async () => {
    const puts: [string, string | undefined][] = [];
    const driver: BlobDriver = {
      ...new MemoryBlobDriver(),
      put: async (key, _data, contentType) => void puts.push([key, contentType]),
    } as BlobDriver;
    const store = new BlobStore("aws", "://content-bucket", { driver });
    await store.put("t", "x");
    await store.put("j", { a: 1 });
    await store.put("b", new Uint8Array(1));
    await store.put("o", "x", { contentType: "text/csv" });
    expect(puts).toEqual([["t", "text/plain"], ["j", "application/json"], ["b", undefined], ["o", "text/csv"]]);
  });

  describe("driver resolution", () => {
    const original = process.env.CLOUDGEAR_BLOB_DRIVER;
    afterEach(() => {
      if (original === undefined) delete process.env.CLOUDGEAR_BLOB_DRIVER;
      else process.env.CLOUDGEAR_BLOB_DRIVER = original;
      delete process.env.CLOUDGEAR_BLOB_RESOLVE_ME;
    });

    test("uses a registered provider driver, created lazily with the physical location", async () => {
      const created: string[] = [];
      registerBlobDriver("gcp", (location) => {
        created.push(location);
        return new MemoryBlobDriver();
      });
      const store = new BlobStore("gcp", "gs://resolve-me");
      expect(created).toEqual([]);

      process.env.CLOUDGEAR_BLOB_RESOLVE_ME = "real-bucket";
      await store.put("k", "v");
      await store.get("k");
      expect(created).toEqual(["real-bucket"]);
    });

    test("an empty location variable is unset", async () => {
      process.env.CLOUDGEAR_BLOB_RESOLVE_ME = "";
      expect(new BlobStore("gcp", "gs://resolve-me").location).toBe("resolve-me");
    });

    test("passes the store's region to its driver", async () => {
    const seen: (string | undefined)[] = [];
    registerBlobDriver("gcp", (_location, options) => {
      seen.push(options.region);
      return new MemoryBlobDriver();
    });
    await new BlobStore("gcp", "gs://regional", { region: "eu-west-1" }).exists("k");
    await new BlobStore("gcp", "gs://plain").exists("k");
    expect(seen).toEqual(["eu-west-1", undefined]);
    expect(new BlobStore("aws", "://region-bucket", { region: "eu-west-1" }).region).toBe("eu-west-1");
  });

  test("fails clearly for a provider with no driver, and retries after a failure", async () => {
      const store = new BlobStore("azure", "az://nowhere");
      await expect(store.get("k")).rejects.toThrow(/No blob driver for provider "azure"/);

      registerBlobDriver("azure", () => new MemoryBlobDriver());
      await expect(store.exists("k")).resolves.toBe(false);
    });

    test("CLOUDGEAR_BLOB_DRIVER=memory shares data per location across instances", async () => {
      process.env.CLOUDGEAR_BLOB_DRIVER = "memory";
      await new BlobStore("aws", "://shared-mem").put("k", "v");
      expect(await new BlobStore("aws", "://shared-mem").getText("k")).toBe("v");
      expect(await new BlobStore("aws", "://other-mem").getText("k")).toBeNull();
    });
  });

  test("location comes from the generated env var, falling back to the name", () => {
    const store = new BlobStore("aws", "://my-blob");
    expect(BlobStore.envVarFor("my-blob")).toBe("CLOUDGEAR_BLOB_MY_BLOB");
    expect(store.location).toBe("my-blob");
    process.env.CLOUDGEAR_BLOB_MY_BLOB = "real-bucket";
    try {
      expect(store.location).toBe("real-bucket");
    } finally {
      delete process.env.CLOUDGEAR_BLOB_MY_BLOB;
    }
  });

  describe("a bucket named after a domain", () => {
    const store = (options = {}) => new BlobStore("aws", "s3://assets.example.com", options);

    test("url() is the bucket name as the host, plus the path prefix and the encoded key", () => {
      expect(store().url()).toBe("https://assets.example.com/");
      expect(store().url("a.png")).toBe("https://assets.example.com/a.png");
      expect(store({ path: "/img-cache/" }).url("a b/c#d.png")).toBe("https://assets.example.com/img-cache/a%20b/c%23d.png");
      expect(new BlobStore("aws", "://assets.example.com").url("x")).toBe("https://assets.example.com/x");
    });

    test("url() follows the deployed physical name, like the driver does", () => {
      process.env.CLOUDGEAR_BLOB_ASSETS_EXAMPLE_COM = "assets-1234.example.org";
      try {
        expect(store().url("k")).toBe("https://assets-1234.example.org/k");
      } finally {
        delete process.env.CLOUDGEAR_BLOB_ASSETS_EXAMPLE_COM;
      }
    });

    test("the name keeps its dots for the driver, and the env var replaces them", async () => {
      process.env.CLOUDGEAR_BLOB_DRIVER = "memory";
      try {
        const s = store({ path: "p" });
        expect(s.name).toBe("assets.example.com");
        expect(BlobStore.envVarFor(s.name)).toBe("CLOUDGEAR_BLOB_ASSETS_EXAMPLE_COM");
        await s.put("k", "v");
        expect(await store({ path: "p" }).getText("k")).toBe("v");
      } finally {
        delete process.env.CLOUDGEAR_BLOB_DRIVER;
      }
    });

    test("url() is the same for every provider and never touches the driver", () => {
      const used = () => Promise.reject(new Error("the driver was used"));
      const failing = { get: used, put: used, delete: used, list: used, exists: used };
      const store = new BlobStore("gcp", "gs://assets.example.com", { driver: failing });
      expect(store.url("k")).toBe("https://assets.example.com/k");
    });

    test("the failing driver in the test above really is used by the other methods", async () => {
      const used = () => Promise.reject(new Error("the driver was used"));
      const store = new BlobStore("gcp", "gs://assets.example.com", { driver: { get: used, put: used, delete: used, list: used, exists: used } });
      await expect(store.get("k")).rejects.toThrow("the driver was used");
    });

    test("keys are encoded per segment and otherwise kept as given", () => {
      const s = store({ path: "img" });
      expect(s.url("")).toBe("https://assets.example.com/img/");
      expect(s.url("q?x=1&y=%20")).toBe("https://assets.example.com/img/q%3Fx%3D1%26y%3D%2520");
      expect(s.url("café/日本.png")).toBe("https://assets.example.com/img/caf%C3%A9/%E6%97%A5%E6%9C%AC.png");
      expect(s.url("/lead")).toBe("https://assets.example.com/img//lead");
      expect(s.url("a/../b")).toBe("https://assets.example.com/img/a/../b");
      expect(() => s.url("\ud800")).toThrow(URIError);
    });
  });

  test("BLOB_OPERATIONS names only real methods", () => {
    for (const method of Object.keys(BLOB_OPERATIONS)) {
      expect(typeof (BlobStore.prototype as any)[method]).toBe("function");
    }
  });
});

describe("BlobStore path prefix", () => {
  test("normalizeBlobPath accepts slashes either way and rejects odd segments", () => {
    expect(normalizeBlobPath("/img-cache/")).toBe("img-cache/");
    expect(normalizeBlobPath("img-cache")).toBe("img-cache/");
    expect(normalizeBlobPath("a/b")).toBe("a/b/");
    expect(normalizeBlobPath("/")).toBe("");
    expect(normalizeBlobPath("")).toBe("");
    for (const bad of ["a//b", "../x", "a/./b", "a/../b"]) expect(() => normalizeBlobPath(bad)).toThrow(/Invalid blob path/);
    expect(normalizeBlobPath("///a///")).toBe("a/");
    expect(normalizeBlobPath("//a/b//")).toBe("a/b/");
    const started = performance.now();
    expect(normalizeBlobPath(`${"/".repeat(200_000)}a${"/".repeat(200_000)}`)).toBe("a/");
    expect(normalizeBlobPath("/".repeat(200_000))).toBe("");
    expect(() => normalizeBlobPath(`a${"/".repeat(100_000)}b`)).toThrow(/Invalid blob path/);
    expect(performance.now() - started).toBeLessThan(1000);
    for (const bad of ["a*", "a?b", "${aws:username}", "x/$y"]) {
      expect(() => normalizeBlobPath(bad)).toThrow(/"\*", "\?" and "\$" are not allowed/);
    }
  });

  test("keys are stored under the prefix and list() strips it again", async () => {
    const shared = new MemoryBlobDriver();
    const root = new BlobStore("aws", "://bucket", { driver: shared });
    const images = new BlobStore("aws", "://bucket", { path: "/img-cache/", driver: shared });
    await root.put("other.txt", "outside");
    await images.put("a.png", "A");
    await images.put("nested/b.png", "B");

    expect(await root.list()).toEqual(["img-cache/a.png", "img-cache/nested/b.png", "other.txt"]);
    expect(await images.list()).toEqual(["a.png", "nested/b.png"]);
    expect(await images.list("nested/")).toEqual(["nested/b.png"]);
    expect(await images.getText("a.png")).toBe("A");
    expect(await images.exists("other.txt")).toBe(false);
    expect(await images.getText("other.txt")).toBeNull();

    await images.delete("a.png");
    expect(await root.exists("img-cache/a.png")).toBe(false);
    expect(images.path).toBe("img-cache/");
  });

  test("grant is a runtime no-op", () => {
    expect(grant(new BlobStore("aws", "://grant-bucket"), "read", "write")).toBeUndefined();
  });
});

describe("BlobStore.client()", () => {
  const original = process.env.CLOUDGEAR_BLOB_DRIVER;
  afterEach(() => {
    if (original === undefined) delete process.env.CLOUDGEAR_BLOB_DRIVER;
    else process.env.CLOUDGEAR_BLOB_DRIVER = original;
  });

  test("returns the provider's own client, bound to the store's region", async () => {
    delete process.env.CLOUDGEAR_BLOB_DRIVER;
    const store = new BlobStore("aws", "://clients", { region: "eu-west-1" });
    const client = await store.client();
    expect(typeof client.send).toBe("function");
    expect(await client.config.region()).toBe("eu-west-1");
    expect(await store.client()).toBe(client);
  });

  test("a driver you pass in can carry a client, and one without says so", async () => {
    const marker = { send: async () => ({}) };
    const withClient = new BlobStore("aws", "://client-bucket", { driver: Object.assign(new MemoryBlobDriver(), { client: marker }) });
    expect(await withClient.client()).toBe(marker as never);
    process.env.CLOUDGEAR_BLOB_DRIVER = "memory";
    await expect(new BlobStore("aws", "://plain-bucket").client()).rejects.toThrow(/has no client/);
  });
});

describe("S3BlobDriver", () => {
  const client = (respond: (name: string, input: any) => any) =>
    ({ send: async (command: any) => respond(command.constructor.name, command.input) }) as any;
  const notFound = (name: string) => Object.assign(new Error(name), { name });

  test("maps missing keys to null/false and rethrows other errors", async () => {
    const missing = new S3BlobDriver("b", client(() => { throw notFound("NoSuchKey"); }));
    expect(await missing.get("k")).toBeNull();
    const head = new S3BlobDriver("b", client(() => { throw notFound("NotFound"); }));
    expect(await head.exists("k")).toBe(false);

    const denied = new S3BlobDriver("b", client(() => { throw notFound("AccessDenied"); }));
    await expect(denied.get("k")).rejects.toThrow("AccessDenied");
    await expect(denied.exists("k")).rejects.toThrow("AccessDenied");
  });

  test("explains that AccessDenied can mean a missing key", async () => {
    const driver = new S3BlobDriver("b", client(() => { throw notFound("AccessDenied"); }));
    await expect(driver.get("k")).rejects.toThrow(/AccessDenied.*missing key when the caller cannot list the whole bucket/);
    await expect(driver.exists("k")).rejects.toThrow(/missing key/);
  });

  test("sends bucket, key and content type, and pages through list results", async () => {
    const seen: any[] = [];
    const driver = new S3BlobDriver(
      "bucket",
      client((name, input) => {
        seen.push([name, input]);
        if (name === "ListObjectsV2Command") {
          return input.ContinuationToken
            ? { Contents: [{ Key: "b" }] }
            : { Contents: [{ Key: "a" }], NextContinuationToken: "t" };
        }
        return {};
      }),
    );
    await driver.put("k", new Uint8Array([1]), "text/plain");
    expect(seen[0]).toEqual(["PutObjectCommand", { Bucket: "bucket", Key: "k", Body: new Uint8Array([1]), ContentType: "text/plain" }]);
    expect(await driver.list("p")).toEqual(["a", "b"]);
    expect(seen.filter(([n]) => n === "ListObjectsV2Command").map(([, i]) => i.Prefix)).toEqual(["p", "p"]);
  });
});
