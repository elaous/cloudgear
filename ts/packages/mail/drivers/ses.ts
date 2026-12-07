import { SESv2Client, SendEmailCommand } from "@aws-sdk/client-sesv2";
import type { MailDriver, MailDriverOptions, MailMessage } from "../driver";

interface SendClient {
  send(command: any): Promise<any>;
}

const content = (data: string) => ({ Data: data, Charset: "UTF-8" });

// The client is given in tests; otherwise one is made for the region.
export function createSesDriver(options: MailDriverOptions, client: SendClient = new SESv2Client(options.region ? { region: options.region } : {})): MailDriver {
  return {
    async send(message: MailMessage) {
      const out = await client.send(
        new SendEmailCommand({
          FromEmailAddress: message.from,
          Destination: {
            ToAddresses: message.to,
            ...(message.cc.length ? { CcAddresses: message.cc } : {}),
            ...(message.bcc.length ? { BccAddresses: message.bcc } : {}),
          },
          ...(message.replyTo.length ? { ReplyToAddresses: message.replyTo } : {}),
          Content: {
            Simple: {
              Subject: content(message.subject),
              Body: { ...(message.text !== undefined ? { Text: content(message.text) } : {}), ...(message.html !== undefined ? { Html: content(message.html) } : {}) },
            },
          },
          ...(Object.keys(message.tags).length ? { EmailTags: Object.entries(message.tags).map(([Name, Value]) => ({ Name, Value })) } : {}),
          ...(message.configurationSet ? { ConfigurationSetName: message.configurationSet } : {}),
        }),
      );
      if (!out.MessageId) throw new Error(`SES accepted the message to ${message.to.join(", ")} but returned no message id`);
      return out.MessageId as string;
    },
  };
}
