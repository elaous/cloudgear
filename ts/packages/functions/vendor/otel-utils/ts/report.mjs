import values from "../spec/values.json" with { type: "json" };
import { date, locale, lower, money, number, validCurrency } from "./shape.mjs";

const UNKNOWN = "<?>";
const MAX_STEPS = 50;
const MAX_FRAMES = 30;
const PUNCTUATION = ".,:;()[]{}=-'\"`!?<>/";
const slot = /\{([a-zA-Z_][a-zA-Z0-9_]*):(number|money|date|locale|currency)\}/g;
const fill = { number, money, date, locale, currency: (v) => (validCurrency(v) ? v : UNKNOWN) };

const patterns = [
  [/"[^"\n]*"|`[^`\n]*`/y, "<value>"],
  [/'[^'\n]*'/y, "<value>"],
  [/[A-Za-z][A-Za-z0-9+.-]*:\/\/[^ \t\n\f\r"'`]+/y, "<url>"],
  [/[^ \t\n\f\r"'`<>()[\]:,;=]+@[^ \t\n\f\r"'`<>()[\]:,;=]+/y, "<email>"],
  [/[^ \t\n\f\r"'`<>()[\]{},;:=]*[/\\][^ \t\n\f\r"'`<>()[\]{},;:=]*/y, "<path>"],
];
const word = /[^ \t\n\f\r.,:;()[\]{}=\-'"`!?<>/\\@|+*#%&$^~]+/y;

const home = new RegExp(`^(?:.*/)?(?:${values.homeFolders.join("|")})/[^/]+/`);
const codeFile = /^[\w$./-]+\.(?:[cm]?[jt]s|[jt]sx|vue|svelte)$/;
const funcName = /^(?:async |new )?[\w$]+(?:\.[\w$<>]+)*(?: \[as [\w$]+\])?$/;
const typeName = /^[A-Za-z]{0,60}(?:Error|Exception)$/;

const at = (re, s, i) => {
  re.lastIndex = i;
  return re.exec(s)?.[0];
};

/** Renders a registry message; every argument is reduced to its kind's shape. */
export function render(registry, code, given) {
  const args = given ?? {};
  if (!Object.hasOwn(registry, code)) return UNKNOWN;
  return registry[code].replace(slot, (_, name, kind) =>
    Object.hasOwn(args, name) ? fill[kind](String(args[name])) : UNKNOWN);
}

/** Keeps the listed words of a third-party error text and masks the rest. */
export function scrub(input, words = []) {
  const own = [words].flat().map((w) => lower(String(w)));
  let text = input;
  const runes = [...text];
  const cut = runes.length > values.maxText;
  if (cut) text = runes.slice(0, values.maxText).join("");
  let out = "";
  let before = "";
  let last = "";
  let prev = "";
  for (let i = 0; i < text.length;) {
    let token;
    let repl;
    for (const [re, mark] of patterns) {
      const m = at(re, text, i);
      if (!m) continue;
      if (m.startsWith("'") && prev && at(word, prev, 0)) continue;
      if (mark === "<path>" && m.length < 2) continue;
      [token, repl] = [m, mark];
      break;
    }
    if (!token) {
      token = at(word, text, i);
      if (token) {
        repl = scrubWord(token, before, last, own);
        [before, last] = [last, lower(token)];
      } else {
        token = String.fromCodePoint(text.codePointAt(i));
        if (PUNCTUATION.includes(token)) repl = token;
        else repl = " \t\r\n".includes(token) ? " " : UNKNOWN;
      }
    }
    if (![" ", ":", "="].includes(repl) && at(word, token, 0) !== token) [before, last] = ["", ""];
    out += repl;
    prev = [...token].at(-1);
    i += token.length;
  }
  const s = out.replace(/<\?>(?: <\?>)+/g, UNKNOWN);
  return cut ? `${s}…` : s;
}

function scrubWord(w, before, previous, extra) {
  const l = lower(w);
  if (/^[0-9]+$/.test(w)) {
    const keep = values.keepAfter;
    return w.length <= 3 && (keep.includes(previous) || keep.includes(`${before} ${previous}`)) ? w : "0".repeat(w.length);
  }
  return values.vocabulary.includes(l) || extra.includes(l) ? w : UNKNOWN;
}

/** A code file without host, home folder or query; anything else is masked. */
export function codePath(source) {
  let path = source.replaceAll("\\", "/");
  if (path.startsWith("node:")) return /^node:[\w/.]+$/.test(path) ? path : UNKNOWN;
  if (/^(?:https?|blob):/i.test(path)) path = path.split(/[?#]/)[0].split("/").at(-1);
  path = path.replace(/^file:\/\//i, "").split(/[?#]/)[0].replace(home, "").split("/").slice(-3).join("/");
  return codeFile.test(path) ? path : UNKNOWN;
}

/** Code locations from an error's stack: no message, host or argument. */
export function frames(stack, message = "") {
  if (typeof stack !== "string") return [];
  const start = message ? stack.indexOf(message) : -1;
  const lines = (start < 0 ? stack : stack.slice(start + message.length)).split("\n");
  const v8 = lines.some((l) => /^\s+at /.test(l));
  const frame = v8 ? /^\s+at (?:async )?(?:(.+?) \()?(.+?):([0-9]+):[0-9]+\)?$/ : /^([^@]*)@(.+?):([0-9]+):[0-9]+$/;
  let out = [];
  for (const line of lines) {
    const m = line.length <= 500 ? frame.exec(line) : null;
    if (!m) {
      if (v8 && line.trim()) out = [];
      continue;
    }
    if (out.length === MAX_FRAMES) continue;
    out.push({ func: funcName.test(m[1] ?? "") ? m[1] : UNKNOWN, file: codePath(m[2]), line: Number(m[3]) });
  }
  return out;
}

/** Steps of one request, enough to replay it; the id belongs to no person. */
export function trail(registry) {
  const start = Date.now();
  const t = {
    id: crypto.randomUUID().replaceAll("-", ""),
    steps: [],
    add(code, args) {
      const known = Object.hasOwn(registry, code) ? code : UNKNOWN;
      t.steps.push({ code: known, message: render(registry, known, args), ms: Date.now() - start });
      if (t.steps.length > MAX_STEPS) t.steps.shift();
    },
  };
  return t;
}

const safely = (read, fallback) => {
  try {
    return read();
  } catch {
    return fallback;
  }
};

/** The only OpenTelemetry attributes to set for a failure. */
export function attributes(registry, code, { args, cause, trail: t, words } = {}) {
  const known = Object.hasOwn(registry, code);
  const a = { "error.code": known ? code : UNKNOWN, "error.message": render(registry, code, args) };
  const message = safely(() => String(cause?.message ?? cause ?? ""), "");
  const thrown = safely(() => frames(cause?.stack, message), []);
  const where = thrown.length ? thrown : frames(new Error().stack).slice(1);
  a["exception.stacktrace"] = where.map((f) => `at ${f.func} (${f.file}:${f.line})`).join("\n");
  if (cause !== undefined && cause !== null) {
    const names = safely(() => [cause.name, cause.constructor?.name], []);
    a["exception.type"] = names.find((n) => typeof n === "string" && typeName.test(n)) ?? UNKNOWN;
    a["exception.message"] = message ? scrub(message, words) : UNKNOWN;
  }
  if (t) {
    a["app.trail.id"] = t.id;
    a["app.trail.steps"] = t.steps.map((s) => `+${s.ms}ms ${s.code} ${s.message}`).join("\n");
  }
  return a;
}
