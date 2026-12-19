import type { VercelRequest, VercelResponse } from "@vercel/node";

function tally(values: string[]) {
  return values.length;
}

export default async function handler(req: VercelRequest, res: VercelResponse) {
  if (req.method !== "GET") {
    res.setHeader("allow", "GET");
    return res.status(405).json({ error: "Method not allowed" });
  }
  const counts = { status: tally([]), kind: tally([]) };
  return res.status(200).json({ items: [], counts });
}
