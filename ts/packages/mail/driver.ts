export type MailProvider = "aws";

// A message ready to send: addresses and text are already checked.
export interface MailMessage {
  from: string;
  to: string[];
  cc: string[];
  bcc: string[];
  replyTo: string[];
  subject: string;
  text?: string;
  html?: string;
  tags: Record<string, string>;
  configurationSet?: string;
}

export interface MailDriver {
  // Resolves to the provider's message id.
  send(message: MailMessage): Promise<string>;
}

export interface MailDriverOptions {
  region?: string;
}

export type MailDriverFactory = (options: MailDriverOptions) => MailDriver | Promise<MailDriver>;

const factories = new Map<string, MailDriverFactory>();

export function registerMailDriver(provider: MailProvider, factory: MailDriverFactory): void {
  factories.set(provider, factory);
}

export async function createMailDriver(provider: MailProvider, options: MailDriverOptions = {}): Promise<MailDriver> {
  if (process.env.CLOUDGEAR_MAIL_DRIVER === "memory") return (await import("./drivers/memory")).createMemoryMailDriver();
  let factory = factories.get(provider);
  if (!factory) {
    if (provider !== "aws") throw new Error(`No mail driver for "${provider}"; register one with registerMailDriver()`);
    factory = (await import("./drivers/ses")).createSesDriver;
    factories.set(provider, factory);
  }
  return factory(options);
}
