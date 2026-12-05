import { isWildcardDomain, type DNS } from "@cloudgear/dns";
import { timed } from "@cloudgear/debug";
import { createMailDriver, type MailDriver, type MailMessage, type MailProvider } from "./driver";

export { createMailDriver, registerMailDriver } from "./driver";
export type { MailDriver, MailDriverFactory, MailDriverOptions, MailMessage, MailProvider } from "./driver";

export { MAILER_FIELDS, MAILER_PROVIDERS } from "./schema.gen";

export interface MailerOptions {
  // The default sender: an address on the domain. Defaults to noreply@<domain>.
  from?: string;
  region?: string;
  // A subdomain of the domain used as the envelope sender.
  mailFromSubdomain?: string;
  // A DMARC policy: none, quarantine or reject.
  dmarcPolicy?: "none" | "quarantine" | "reject";
  configurationSet?: string;
  driver?: MailDriver;
}

export interface SendMail {
  to: string | string[];
  cc?: string | string[];
  bcc?: string | string[];
  replyTo?: string | string[];
  // Defaults to the mailer's sender.
  from?: string;
  subject: string;
  // At least one of text and html.
  text?: string;
  html?: string;
  // Provider tags, for reports.
  tags?: Record<string, string>;
}

// SES v2 accepts at most 50 recipients and a message under 40 MB; the text, html and subject are kept under 10 MB.
export const MAX_RECIPIENTS = 50;
export const MAX_BODY_BYTES = 10_000_000;
const MAX_TAGS = 50;

const ADDRESS = /^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]{1,64}@((?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63})$/;
const NAMED = /^[^<>"\r\n]{1,100} <([^<>\s]+)>$/;
const TAG = /^[A-Za-z0-9_-]{1,256}$/;

// The address inside "Name <address>", and its domain.
export function addressDomain(address: string): string {
  const bare = NAMED.exec(address)?.[1] ?? address;
  const match = ADDRESS.exec(bare);
  if (!match) throw new Error(`Invalid email address "${address}"`);
  return match[1]!.toLowerCase();
}

const list = (value: string | string[] | undefined): string[] => (value === undefined ? [] : Array.isArray(value) ? value : [value]);

// Constructing does nothing; `cloudgear apply` verifies the domain with the records it writes through the Dns.
export class Mailer {
  private driverPromise?: Promise<MailDriver>;
  readonly domain: string;

  constructor(
    readonly provider: MailProvider,
    readonly dns: DNS,
    readonly options: MailerOptions = {},
  ) {
    if (provider !== "aws") throw new Error(`Mail provider "${provider}" is not supported yet (supported: aws)`);
    if (isWildcardDomain(dns.domain)) throw new Error(`A wildcard domain cannot send mail; use "${dns.domain.slice(2)}"`);
    this.domain = dns.domain;
    if (options.from !== undefined && !this.onDomain(options.from)) throw new Error(`The sender "${options.from}" is not on the domain ${this.domain}`);
    if (options.mailFromSubdomain !== undefined && !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(options.mailFromSubdomain)) throw new Error(`Invalid mail-from subdomain "${options.mailFromSubdomain}": use one label of lower case letters, digits and "-"`);
    if (options.dmarcPolicy !== undefined && !["none", "quarantine", "reject"].includes(options.dmarcPolicy)) throw new Error(`Invalid DMARC policy "${options.dmarcPolicy}": use none, quarantine or reject`);
    if (options.driver) this.driverPromise = Promise.resolve(options.driver);
  }

  static envVarFor(domain: string): string {
    return `CLOUDGEAR_MAILER_${domain.toUpperCase().replace(/[^A-Z0-9]/g, "_")}`;
  }

  // The sender used when a message names none.
  get from(): string {
    return process.env[Mailer.envVarFor(this.domain)] ?? this.options.from ?? `noreply@${this.domain}`;
  }

  // Whether the address is on the domain or one of its subdomains, which the verification covers.
  private onDomain(address: string): boolean {
    const domain = addressDomain(address);
    return domain === this.domain || domain.endsWith(`.${this.domain}`);
  }

  private checked(input: SendMail): MailMessage {
    const to = list(input.to);
    const cc = list(input.cc);
    const bcc = list(input.bcc);
    if (!to.length) throw new Error("A message needs at least one recipient in `to`");
    if (to.length + cc.length + bcc.length > MAX_RECIPIENTS) throw new Error(`A message goes to at most ${MAX_RECIPIENTS} recipients`);
    for (const address of [...to, ...cc, ...bcc, ...list(input.replyTo)]) addressDomain(address);
    const from = input.from ?? this.from;
    if (!this.onDomain(from)) throw new Error(`The sender "${from}" is not on the domain ${this.domain}, which is the one that is verified`);
    if (typeof input.subject !== "string" || input.subject === "" || input.subject.length > 998 || /[\r\n]/.test(input.subject)) throw new Error("The subject must be one line of 1 to 998 characters");
    if (input.text === undefined && input.html === undefined) throw new Error("A message needs a `text` or an `html` body");
    if (Buffer.byteLength(input.subject) + Buffer.byteLength(input.text ?? "") + Buffer.byteLength(input.html ?? "") > MAX_BODY_BYTES) throw new Error(`The message is over ${MAX_BODY_BYTES} bytes`);
    const tags = input.tags ?? {};
    if (Object.keys(tags).length > MAX_TAGS) throw new Error(`A message has at most ${MAX_TAGS} tags`);
    for (const [name, value] of Object.entries(tags)) if (!TAG.test(name) || !TAG.test(value)) throw new Error(`Invalid tag "${name}": names and values use letters, digits, "_" and "-" (1 to 256 characters)`);
    return {
      from,
      to,
      cc,
      bcc,
      replyTo: list(input.replyTo),
      subject: input.subject,
      ...(input.text !== undefined ? { text: input.text } : {}),
      ...(input.html !== undefined ? { html: input.html } : {}),
      tags,
      ...(this.options.configurationSet ? { configurationSet: this.options.configurationSet } : {}),
    };
  }

  // Resolves to the provider's message id.
  async send(input: SendMail): Promise<string> {
    const message = this.checked(input);
    const driver = await this.driver();
    return timed("mail", `send to ${message.to.length} recipient(s)`, () => driver.send(message));
  }

  driver(): Promise<MailDriver> {
    this.driverPromise ??= createMailDriver(this.provider, this.options.region ? { region: this.options.region } : {}).catch((err) => {
      this.driverPromise = undefined;
      throw err;
    });
    return this.driverPromise;
  }
}
