import type { MailDriver, MailMessage } from "../driver";

const sent: (MailMessage & { id: string })[] = [];

export class MemoryMailDriver implements MailDriver {
  async send(message: MailMessage) {
    const id = `memory-${sent.length + 1}`;
    sent.push({ ...message, id });
    return id;
  }
}

export const memoryMail = (): readonly (MailMessage & { id: string })[] => sent;

export const resetMemoryMail = (): void => {
  sent.length = 0;
};

export const createMemoryMailDriver = (): MemoryMailDriver => new MemoryMailDriver();
