// Records what Bun.Glob matches, for the Go port of site globs to reproduce. Deterministic.
import fs from "node:fs";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-glob.ts out.json");

let seed = 1234567;
const rand = (n: number) => {
  seed = (seed * 1103515245 + 12345) & 0x7fffffff;
  return seed % n;
};
const pick = <T,>(list: readonly T[]): T => list[rand(list.length)]!;

const PATTERN_PARTS = ["a", "b", "ab", ".", "*", "**", "?", "/", "**/", "/**", "[ab]", "[!a]", "[^a]", "[a-c]", "{a,b}", "{a,b/c}", "{,a}", "\\*", "\\a", "x", "*.js", ".a", "é", "[é]", "[a-é]", "日", "?é"];
const KEY_PARTS = ["a", "b", "c", ".", "/", "x", "ab", "a.js", ".a", "*", "?", "é", "日", "😀"];
const cases: [string, string, boolean][] = [];
const seen = new Set<string>();
const literal = ["é.txt", "日本.html", "😀.png", "index.html", "assets/app.js", "assets/img/logo.png", "a/b/c.txt", ".well-known/x", "a.b.c", "dir/_", "dir/sub/_", "**", "*", ""];
const patterns = ["?.txt", "??.html", "?.png", "[é].txt", "[a-z].txt", "[!a]*", "*", "**", "**/*", "*.html", "assets/**", "assets/*", "assets/**/*.png", "**/*.js", "a/**/c.txt", "{a,b}/*", "[ab]*", "?", "a?c", ".*", "**/.*", "*/_", "**/_", "dir/**", "{index.html,assets/**}", "a/{b,c}/**", "!a", "[!a]*", "\\*", "a\\*"];
for (const pattern of patterns) for (const key of literal) cases.push([pattern, key, new Bun.Glob(pattern).match(key)]);
for (let i = 0; i < 6000; i++) {
  const pattern = Array.from({ length: 1 + rand(5) }, () => pick(PATTERN_PARTS)).join("");
  const key = Array.from({ length: 1 + rand(5) }, () => pick(KEY_PARTS)).join("");
  const id = `${pattern}\0${key}`;
  if (seen.has(id)) continue;
  seen.add(id);
  let matched: boolean | null;
  try {
    matched = new Bun.Glob(pattern).match(key);
  } catch {
    matched = null;
  }
  if (matched !== null) cases.push([pattern, key, matched]);
}
fs.writeFileSync(out, `${JSON.stringify(cases)}\n`);
console.log(`${cases.length} cases, ${cases.filter((c) => c[2]).length} matching`);
