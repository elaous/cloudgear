import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { Mailer } from "@cloudgear/mail";

const dns = new DNS("aws", "example.com");
const mailer = new Mailer("aws", dns, { from: "hello@example.com", dmarcPolicy: "quarantine", mailFromSubdomain: "bounce" });

export async function welcome() {
  await mailer.send({ to: "a@b.org", subject: "Hi", text: "Hello" });
  return {};
}

new FunctionRouter("aws").url("POST", "/welcome", welcome);
