import values from "../spec/values.json" with { type: "json" };

const grouping = "[.,'_ ⍽˽]";
const signed = "[-−+]?";
const core = `0(?:${grouping}000|${grouping}00${grouping}000)?(?:[.,]0{1,4})?`;
const clock = String.raw`hh?:mm(?::ss(?:\.f)?)?(?:[ ⍽˽]?a)?(?:Z|[+-]hh(?::?mm)?)?`;
const ymd = "yyyy[-/.](?:mm?[-/.]dd?|dd[-/.]mm)";
const dmy = "(?:dd?|mm?|xx?)[-/.](?:dd?|mm?|xx?)[-/.](?:yyyy|yy)";

const numberMask = new RegExp(`^(?:${signed}${core}|\\(${core}\\))$`);
const moneyMask = new RegExp(`^${signed}(?:¤[ ⍽˽]?)?(?:${signed}${core}|\\(${core}\\))(?:[ ⍽˽]?¤)?$`);
const dateMask = new RegExp(`^(?:(?:${ymd}|${dmy})(?:(?:T| |, )${clock})?|${clock})$`);
const layoutMask = /^other:[0/\\.,;?]{1,40}$/;
const dateParts = /^([0-9]{1,4})([-/.])([0-9]{1,2})([-/.])([0-9]{1,4})(?:(T| |, )(.+))?$/;
const timeParts = /^([0-9]{1,2}):[0-9]{2}(:[0-9]{2}(\.[0-9]+)?)?([ \u00a0\u202f]?[AaPp]\.?[Mm]\.?)?(Z|[+-][0-9]{2}(:?[0-9]{2})?)?$/;

const spaces = new Map([[" ", " "], ["\u00a0", "⍽"], ["\u202f", "˽"], ["\u2009", "˽"]]);
const separators = new Map([[".", "."], [",", ","], ["_", "_"], ["'", "'"], ["’", "'"], ...spaces]);
const scripts = {
  latin: /\p{Script=Latin}/u, cyrillic: /\p{Script=Cyrillic}/u, greek: /\p{Script=Greek}/u,
  arabic: /\p{Script=Arabic}/u, hebrew: /\p{Script=Hebrew}/u, devanagari: /\p{Script=Devanagari}/u,
  han: /\p{Script=Han}/u, kana: /[\p{Script=Hiragana}\p{Script=Katakana}]/u, hangul: /\p{Script=Hangul}/u,
  thai: /\p{Script=Thai}/u,
};

const fixed = (s) => s === "too_long" || s === "empty";
export const validNumber = (s) => fixed(s) || layoutMask.test(s) || numberMask.test(s);
export const validMoney = (s) => fixed(s) || layoutMask.test(s) || moneyMask.test(s);
export const validDate = (s) => s === "other" || fixed(s) || dateMask.test(s);
export const validCurrency = (c) => values.currencies.includes(c);
export const validScript = (s) => s === "other" || s === "none" || Object.hasOwn(scripts, s);

function guard(s) {
  if (s === "") return "empty";
  return [...s].length > values.maxInput ? "too_long" : null;
}

export function number(s) {
  return guard(s) ?? numberCore(s) ?? layout(s);
}

export function money(s) {
  const bad = guard(s);
  if (bad) return bad;
  let lead = "";
  let rest = s;
  if (/^[-−+]/.test(rest)) [lead, rest] = [rest[0], rest.slice(1)];
  let before = "";
  let after = "";
  const all = [...values.currencies, ...values.symbols];
  const head = all.find((c) => rest.startsWith(c));
  const end = head ? undefined : all.find((c) => rest.endsWith(c));
  if (head) {
    rest = rest.slice(head.length);
    const sp = spaces.get(rest[0]);
    before = `¤${sp ?? ""}`;
    if (sp) rest = rest.slice(1);
  } else if (end) {
    rest = rest.slice(0, -end.length);
    const sp = spaces.get(rest.at(-1));
    after = `${sp ?? ""}¤`;
    if (sp) rest = rest.slice(0, -1);
  }
  if (before === "") [rest, lead] = [lead + rest, ""];
  const m = numberCore(rest);
  return m === null ? layout(s) : lead + before + m + after;
}

function numberCore(input) {
  let s = input;
  let pre = "";
  let post = "";
  if (/^[-−+]/.test(s)) [pre, s] = [s[0], s.slice(1)];
  else if (s.length > 2 && s.startsWith("(") && s.endsWith(")")) [pre, post, s] = ["(", ")", s.slice(1, -1)];
  const runs = [];
  const seps = [];
  let run = "";
  for (const r of s) {
    if (r >= "0" && r <= "9") {
      run += r;
      continue;
    }
    const m = separators.get(r);
    if (!m || !run) return null;
    runs.push(run);
    seps.push(m);
    run = "";
  }
  if (!run) return null;
  runs.push(run);
  const body = mask(runs, seps);
  return body === null ? null : pre + body + post;
}

const zeros = (run) => "0000".slice(0, Math.min(run.length, 4));

function mask(allRuns, allSeps) {
  let runs = allRuns;
  let seps = allSeps;
  const n = seps.length;
  if (n === 0) return "0";
  const last = seps[n - 1];
  const point = last === "." || last === ",";
  if (n === 1) {
    if (runs[1].length === 3 && runs[0].length <= 3 && runs[0][0] !== "0") return `0${last}000`;
    return point ? `0${last}${zeros(runs[1])}` : null;
  }
  let fraction = "";
  if (point && seps[n - 2] !== last) {
    fraction = last + zeros(runs[n]);
    runs = runs.slice(0, n);
    seps = seps.slice(0, n - 1);
  }
  const g = seps[0];
  if (seps.some((s) => s !== g)) return null;
  if (groups(runs, 3)) return `0${g}000${fraction}`;
  return runs.length > 2 && groups(runs, 2) ? `0${g}00${g}000${fraction}` : null;
}

function groups(runs, size) {
  if (runs[0].length > size || runs.at(-1).length !== 3) return false;
  return runs.slice(1, -1).every((r) => r.length === size);
}

function layout(s) {
  let out = "other:";
  let other = false;
  for (const r of s) {
    if (/\p{Nd}/u.test(r)) out += "0";
    else if ("/\\.,;".includes(r)) out += r;
    else {
      if (!other) out += "?";
      other = true;
      continue;
    }
    other = false;
  }
  return out;
}

export function date(s) {
  const bad = guard(s);
  if (bad) return bad;
  const t = clockMask(s);
  if (t) return t;
  const p = dateParts.exec(s);
  if (!p) return "other";
  const d = datePattern(p[1], p[2], p[3], p[4], p[5]);
  if (!d) return "other";
  if (!p[6]) return d;
  const at = clockMask(p[7]);
  return at ? d + p[6] + at : "other";
}

const within = (n, max) => n >= 1 && n <= max;

function datePattern(a, s1, b, s2, c) {
  const [x, y, z] = [Number(a), Number(b), Number(c)];
  if (a.length === 4 && c.length <= 2) {
    if (within(y, 12) && within(z, 31)) return `yyyy${s1}${"m".repeat(b.length)}${s2}${"d".repeat(c.length)}`;
    return within(z, 12) && within(y, 31) && b.length === 2 && c.length === 2 ? `yyyy${s1}dd${s2}mm` : null;
  }
  if (a.length > 2 || (c.length !== 4 && c.length !== 2)) return null;
  let parts;
  if (within(x, 12) && within(y, 12)) parts = ["x", "x"];
  else if (within(x, 31) && within(y, 12)) parts = ["d", "m"];
  else if (within(x, 12) && within(y, 31)) parts = ["m", "d"];
  else return null;
  return parts[0].repeat(a.length) + s1 + parts[1].repeat(b.length) + s2 + "y".repeat(c.length);
}

function clockMask(s) {
  const p = timeParts.exec(s);
  if (!p || Number(p[1]) > 23) return null;
  let m = `${"h".repeat(p[1].length)}:mm`;
  if (p[2]) m += ":ss";
  if (p[3]) m += ".f";
  if (p[4]) m += `${spaces.get(p[4][0]) ?? ""}a`;
  const zone = p[5];
  if (zone === "Z") m += "Z";
  else if (zone) m += zone[0] + { 3: "hh", 5: "hhmm", 6: "hh:mm" }[zone.length];
  return m;
}

/** Folds ASCII only, so no other letter turns into a listed word. */
export const lower = (s) => s.replace(/[A-Z]+/g, (m) => m.toLowerCase());

export function language(tag) {
  const l = lower(tag).replaceAll("_", "-").split("-")[0];
  return values.languages.includes(l) ? l : "other";
}

export function locale(tag) {
  const l = language(tag);
  if (l === "other") return l;
  const parts = tag.replaceAll("_", "-").split("-").slice(1);
  const extension = parts.findIndex((p) => p.length === 1);
  const region = parts.slice(0, extension < 0 ? parts.length : extension).map((p) => p.toUpperCase())
    .find((p) => values.regions.includes(p));
  return region ? `${l}-${region}` : l;
}

export function script(text) {
  const count = new Map();
  let best = "none";
  for (const r of text) {
    if (!/\p{L}/u.test(r)) continue;
    const name = Object.keys(scripts).find((k) => scripts[k].test(r)) ?? "other";
    count.set(name, (count.get(name) ?? 0) + 1);
    if (count.get(name) > (count.get(best) ?? 0)) best = name;
  }
  return best;
}
