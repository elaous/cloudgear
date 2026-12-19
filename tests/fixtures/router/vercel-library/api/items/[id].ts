import type { VercelRequest, VercelResponse } from "@vercel/node";

export default async function handler(req: VercelRequest, res: VercelResponse) {
  const id = req.query.id;
  if (typeof id !== "string") return res.status(400).json({ error: "Bad id" });
  return res.redirect(307, `/items/${id}`);
}
