import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { Mailer } from "@cloudgear/mail";

const dns = new DNS("aws", "example.com", { manageZone: true });
const mailer = new Mailer("aws", dns);

export async function welcome() {
  await mailer.send({ to: "a@b.org", subject: "Hi", text: "Hello" });
  return {};
}

new FunctionRouter("aws").url("POST", "/welcome", welcome);
