import { decodeConfig } from "../src/config/schema";
import { afterEach, describe, expect, test } from "bun:test";
import { DNS } from "@cloudgear/dns";
import { Mailer, addressDomain } from "@cloudgear/mail";
import { createSesDriver } from "@cloudgear/mail/drivers/ses";
import { memoryMail, resetMemoryMail } from "@cloudgear/mail/drivers/memory";
import { MAILER_FIELDS, MAILER_PROVIDERS } from "@cloudgear/mail";

const dns = new DNS("aws", "example.com");
const mailer = (options = {}) => new Mailer("aws", dns, { driver: { send: async (message) => (sent.push(message), "id-1") }, ...options });
const sent: any[] = [];

afterEach(() => {
  sent.length = 0;
  resetMemoryMail();
  delete process.env.CLOUDGEAR_MAIL_DRIVER;
  delete process.env.CLOUDGEAR_MAILER_EXAMPLE_COM;
});

describe("Mailer declaration", () => {
  test("the schema lists the provider and the fields", () => {
    expect(MAILER_PROVIDERS).toEqual(["aws"]);
    expect(MAILER_FIELDS).toEqual(["provider", "name", "dns", "from", "region", "mail_from_subdomain", "dmarc_policy", "configuration_set", "options"]);
  });

  test("the sender defaults to noreply on the domain, and the environment names another", () => {
    expect(mailer().from).toBe("noreply@example.com");
    expect(mailer({ from: "hello@example.com" }).from).toBe("hello@example.com");
    process.env.CLOUDGEAR_MAILER_EXAMPLE_COM = "deploy@example.com";
    expect(mailer({ from: "hello@example.com" }).from).toBe("deploy@example.com");
    expect(Mailer.envVarFor("mail.example.co.uk")).toBe("CLOUDGEAR_MAILER_MAIL_EXAMPLE_CO_UK");
  });

  test("refuses what cannot work", () => {
    expect(() => new Mailer("gcp" as never, dns)).toThrow('Mail provider "gcp" is not supported yet (supported: aws)');
    expect(() => new Mailer("aws", new DNS("aws", "*.example.com"))).toThrow('A wildcard domain cannot send mail; use "example.com"');
    expect(() => mailer({ from: "me@other.org" })).toThrow('The sender "me@other.org" is not on the domain example.com');
    expect(() => mailer({ mailFromSubdomain: "Bad.Sub" })).toThrow("Invalid mail-from subdomain");
    expect(() => mailer({ dmarcPolicy: "maybe" as never })).toThrow('Invalid DMARC policy "maybe": use none, quarantine, reject');
    expect(() => mailer({ configurationSet: "bad name" })).toThrow('Invalid configuration set "bad name"');
  });

  test("a sender on a subdomain is covered by the verified domain", () => {
    expect(() => mailer({ from: "Support <help@eu.example.com>" })).not.toThrow();
    expect(addressDomain("Support <HELP@EU.Example.com>")).toBe("eu.example.com");
    expect(() => addressDomain("not an address")).toThrow('Invalid email address "not an address"');
  });
});

describe("addresses", () => {
  test("accepts punycode domains and plain display names, and refuses malformed addresses", () => {
    expect(addressDomain("user@example.xn--p1ai")).toBe("example.xn--p1ai");
    expect(addressDomain("Jane O'Neil <jane@x.org>")).toBe("x.org");
    for (const bad of [".a@x.org", "a.@x.org", "a..b@x.org", "a@x", "a@bücher.de", `${"a".repeat(65)}@x.org`, `a@${"b".repeat(250)}.org`, '"Doe, John" <a@x.org>', "Jos\u00e9 <a@x.org>", "evil@other.org <a@example.com>"]) {
      expect(() => addressDomain(bad)).toThrow("Invalid email address");
    }
    expect(() => addressDomain("Doe, John <a@x.org>")).toThrow("a display name is plain words");
  });

  test("an empty environment override is ignored and a foreign one is named in the error", async () => {
    process.env.CLOUDGEAR_MAILER_EXAMPLE_COM = "";
    expect(mailer({ from: "hello@example.com" }).from).toBe("hello@example.com");
    process.env.CLOUDGEAR_MAILER_EXAMPLE_COM = "me@other.org";
    await expect(mailer().send({ to: "a@x.org", subject: "S", text: "t" })).rejects.toThrow("(from CLOUDGEAR_MAILER_EXAMPLE_COM) is not on the domain example.com");
  });
});

describe("send", () => {
  test("copies what the caller passed, so a later change cannot alter a checked message", async () => {
    const to = ["a@x.org"];
    const tags = { k: "v" };
    const pending = mailer().send({ to, subject: "S", text: "t", tags });
    to.push("b@x.org");
    tags.k = "changed";
    await pending;
    expect(sent[0].to).toEqual(["a@x.org"]);
    expect(sent[0].tags).toEqual({ k: "v" });
  });

  test("refuses a body that is not text", async () => {
    await expect(mailer().send({ to: "a@x.org", subject: "S", text: null as never })).rejects.toThrow("The text body must be a string");
  });

  test("hands the driver a checked message with lists and the default sender", async () => {
    expect(await mailer().send({ to: "a@x.org", subject: "Hi", text: "hello", tags: { campaign: "welcome" } })).toBe("id-1");
    expect(sent[0]).toEqual({ from: "noreply@example.com", to: ["a@x.org"], cc: [], bcc: [], replyTo: [], subject: "Hi", text: "hello", tags: { campaign: "welcome" } });
    await mailer({ configurationSet: "main" }).send({ to: ["a@x.org", "b@x.org"], cc: "c@x.org", bcc: ["d@x.org"], replyTo: "r@x.org", from: "other@example.com", subject: "S", html: "<b>x</b>" });
    expect(sent[1]).toMatchObject({ from: "other@example.com", to: ["a@x.org", "b@x.org"], cc: ["c@x.org"], bcc: ["d@x.org"], replyTo: ["r@x.org"], html: "<b>x</b>", configurationSet: "main" });
    expect("text" in sent[1]).toBe(false);
  });

  test("checks the message before any driver is called", async () => {
    const m = mailer();
    await expect(m.send({ to: [], subject: "S", text: "t" })).rejects.toThrow("at least one recipient");
    await expect(m.send({ to: "bad", subject: "S", text: "t" })).rejects.toThrow('Invalid email address "bad"');
    await expect(m.send({ to: "a@x.org", subject: "S" })).rejects.toThrow("needs a `text` or an `html` body");
    await expect(m.send({ to: "a@x.org", subject: "two\nlines", text: "t" })).rejects.toThrow("one line");
    await expect(m.send({ to: "a@x.org", subject: "", text: "t" })).rejects.toThrow("one line");
    await expect(m.send({ to: "a@x.org", from: "me@other.org", subject: "S", text: "t" })).rejects.toThrow("is not on the domain example.com");
    await expect(m.send({ to: Array.from({ length: 51 }, (_, i) => `u${i}@x.org`), subject: "S", text: "t" })).rejects.toThrow("at most 50 recipients");
    await expect(m.send({ to: "a@x.org", subject: "S", text: "x".repeat(10_000_001) })).rejects.toThrow("over 10000000 bytes");
    await expect(m.send({ to: "a@x.org", subject: "S", text: "t", tags: { "bad name": "v" } })).rejects.toThrow('Invalid tag "bad name"');
    expect(sent).toHaveLength(0);
  });

  test("CLOUDGEAR_MAIL_DRIVER=memory records what would be sent", async () => {
    process.env.CLOUDGEAR_MAIL_DRIVER = "memory";
    const id = await new Mailer("aws", dns).send({ to: "a@x.org", subject: "S", text: "t" });
    expect(id).toBe("memory-1");
    expect(memoryMail()).toHaveLength(1);
    expect(memoryMail()[0]).toMatchObject({ id: "memory-1", to: ["a@x.org"], from: "noreply@example.com" });
  });
});

describe("SES driver", () => {
  const message = { from: "noreply@example.com", to: ["a@x.org"], cc: ["c@x.org"], bcc: [], replyTo: ["r@x.org"], subject: "Hi", text: "plain", html: "<p>rich</p>", tags: { campaign: "welcome" }, configurationSet: "main" };

  test("sends a SendEmail command with the destination, content, tags and configuration set", async () => {
    const calls: any[] = [];
    const driver = createSesDriver({}, { send: async (command) => (calls.push(command.input), { MessageId: "ses-9" }) });
    expect(await driver.send(message)).toBe("ses-9");
    expect(calls[0]).toEqual({
      FromEmailAddress: "noreply@example.com",
      Destination: { ToAddresses: ["a@x.org"], CcAddresses: ["c@x.org"] },
      ReplyToAddresses: ["r@x.org"],
      Content: { Simple: { Subject: { Data: "Hi", Charset: "UTF-8" }, Body: { Text: { Data: "plain", Charset: "UTF-8" }, Html: { Data: "<p>rich</p>", Charset: "UTF-8" } } } },
      EmailTags: [{ Name: "campaign", Value: "welcome" }],
      ConfigurationSetName: "main",
    });
  });

  test("leaves out what is empty, and fails when SES returns no id", async () => {
    const calls: any[] = [];
    const driver = createSesDriver({}, { send: async (command) => (calls.push(command.input), {}) });
    await expect(driver.send({ from: "a@example.com", to: ["b@x.org"], cc: [], bcc: [], replyTo: [], subject: "S", text: "t", tags: {} })).rejects.toThrow("returned no message id");
    expect(calls[0]).toEqual({ FromEmailAddress: "a@example.com", Destination: { ToAddresses: ["b@x.org"] }, Content: { Simple: { Subject: { Data: "S", Charset: "UTF-8" }, Body: { Text: { Data: "t", Charset: "UTF-8" } } } } });
  });
});

describe("the TypeScript CLI and a config with a mailer", () => {
  test("refuses to read it, so a mailer is never dropped silently", () => {
    expect(() => decodeConfig('project: "p"\nprovider: "aws"\nmailer {\n  provider: "aws"\n  domain: "example.com"\n}\n')).toThrow("this config declares a mailer, which only the Go CLI reads");
  });
});
