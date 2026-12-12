import { describe, expect, test } from "bun:test";
import type { DNS } from "../packages/dns";
import { addressDomain, Mailer, type MailDriver, type MailMessage, type MailProvider } from "../packages/mail";
import cases from "../../tests/conformance/mail.json";
import { expand, withEnv } from "./conformance-support";

const dns = (domain: string) => ({ domain }) as DNS;
const optionsOf = (c: any) => ({ ...c.options });

describe("mail conformance", () => {
  test("addressDomain", () => {
    expect(cases.addressDomain.length).toBeGreaterThan(0);
    for (const raw of cases.addressDomain) {
      const c = expand(raw);
      if ("error" in c) expect(() => addressDomain(c.in), c.in).toThrow(c.error);
      else expect(addressDomain(c.in), c.in).toBe(c.out);
    }
  });

  test("mailer", () => {
    expect(cases.mailer.length).toBeGreaterThan(0);
    for (const raw of cases.mailer) {
      const c = expand(raw);
      const make = () => new Mailer((c.provider ?? "aws") as MailProvider, dns(c.domain), optionsOf(c));
      if ("error" in c) expect(make, c.domain).toThrow(c.error);
      else expect(make, c.domain).not.toThrow();
    }
  });

  test("envVar", () => {
    for (const c of cases.envVar) expect(Mailer.envVarFor(c.in)).toBe(c.out);
  });

  test("sender", () => {
    expect(cases.sender.length).toBeGreaterThan(0);
    for (const c of cases.sender) {
      const mailer = new Mailer("aws", dns(c.domain), optionsOf(c));
      withEnv(Mailer.envVarFor(c.domain), "env" in c ? (c.env as string) : null, () => expect(mailer.from).toBe(c.out));
    }
  });

  test("send", async () => {
    expect(cases.send.length).toBeGreaterThan(0);
    for (const raw of cases.send) {
      const c = expand(raw);
      const sent: MailMessage[] = [];
      const driver: MailDriver = { send: async (message) => (sent.push(message), "id-1") };
      const mailer = new Mailer("aws", dns(c.domain), { ...optionsOf(c), driver });
      const send = () => withEnv(Mailer.envVarFor(c.domain), "env" in c ? c.env : null, () => mailer.send(c.message));
      if ("error" in c) {
        await expect(send(), JSON.stringify(c.message).slice(0, 80)).rejects.toThrow(c.error);
        expect(sent).toHaveLength(0);
        continue;
      }
      expect(await send()).toBe("id-1");
      if (c.out !== true) expect(sent[0], JSON.stringify(c.message).slice(0, 80)).toEqual(c.out);
    }
  });
});
