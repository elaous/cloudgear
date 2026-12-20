import type { VercelRequest, VercelResponse } from "@vercel/node";

type Handler = (req: VercelRequest, res: VercelResponse) => unknown;
type Matcher = { load: () => Promise<{ default: Handler }>; names: string[]; regex: RegExp };

export const routes = new Map<string, () => Promise<{ default: Handler }>>(
  Object.entries({
    "/api/items": () => import("./items.js"),
    "/api/items/{id}": () => import("./items/[id].js"),
  }),
);

const matchers: Matcher[] = [...routes].map(([template, load]) => {
  const names: string[] = [];
  const pattern = template.replace(/\{(\w+)\}/g, (_, name: string) => {
    names.push(name);
    return "([^/]+)";
  });
  return { load, names, regex: new RegExp(`^${pattern}$`) };
});

export default async function handler(req: VercelRequest, res: VercelResponse) {
  const pathname = new URL(req.url ?? "/", "https://router.invalid").pathname;
  for (const m of matchers) {
    const hit = m.regex.exec(pathname);
    if (!hit) continue;
    m.names.forEach((name, i) => {
      if (req.query[name] === undefined) req.query[name] = hit[i + 1];
    });
    try {
      return await (await m.load()).default(req, res);
    } catch (error) {
      console.error("router handler failed", error);
      return res.status(500).json({ error: "Internal error" });
    }
  }
  return res.status(404).json({ error: "Not found" });
}
