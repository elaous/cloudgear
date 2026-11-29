// Records what the type-aware analyzer knows about every fixture and example file, for the Go front end to match:
// the references of each top-level declaration, what each call, `new` or property access resolves to, and the
// environment variables each function reaches.
// Usage: bun scripts/oracle-binder.ts <out-dir>
import fs from "node:fs";
import path from "node:path";
import { Node, Project, type SourceFile, type Symbol as MorphSymbol } from "ts-morph";
import { scanEnvUse } from "../src/analyze/envuse";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-binder.ts <out-dir>");
const repo = path.resolve(import.meta.dir, "..");
process.chdir(repo);

const files: string[] = [];
const walk = (dir: string) => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (["node_modules", "dist", ".cloudgear"].includes(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(full);
    else if (/\.tsx?$/.test(entry.name) && !entry.name.endsWith(".d.ts")) files.push(full);
  }
};
walk(path.join(repo, "tests/fixtures"));
walk(path.join(repo, "tests/binder-fixtures"));
walk(path.join(repo, "examples"));
files.sort();

const findUp = (dir: string, name: string): string | undefined => {
  for (let current = dir; ; current = path.dirname(current)) {
    const candidate = path.join(current, name);
    if (fs.existsSync(candidate)) return candidate;
    if (path.dirname(current) === current) return undefined;
  }
};
const packageNames = new Map<string, string | undefined>();
const packageOf = (file: string): string | undefined => {
  const dir = path.dirname(file);
  if (!packageNames.has(dir)) {
    const pkg = findUp(dir, "package.json");
    packageNames.set(dir, pkg ? JSON.parse(fs.readFileSync(pkg, "utf8")).name : undefined);
  }
  return packageNames.get(dir);
};
const rel = (file: string) => path.relative(repo, file);

// One project per tsconfig, as the analyzer builds one per entry.
const groups = new Map<string, string[]>();
for (const file of files) {
  const config = findUp(path.dirname(file), "tsconfig.json") ?? "";
  groups.set(config, [...(groups.get(config) ?? []), file]);
}

const resolveAlias = (symbol: MorphSymbol | undefined) => (symbol?.isAlias() ? symbol.getAliasedSymbol() : symbol);
const byteOffset = (node: Node) => Buffer.byteLength(node.getSourceFile().getFullText().slice(0, node.getStart()));
const skipParent = (n: Node) => {
  const p = n.getParent();
  // A re-exported name is reported as the import list that holds it.
  return n.getKindName() === "SyntaxList" || !p || Node.isImportSpecifier(p) || Node.isExportSpecifier(p) || Node.isImportClause(p) || Node.isNamespaceImport(p) || Node.isTypeReference(p) || Node.isTypeQuery(p) || Node.isExpressionWithTypeArguments(p) || Node.isQualifiedName(p);
};
const isAppFile = (file: SourceFile) => !file.isDeclarationFile() && !file.isInNodeModules() && !(packageOf(file.getFilePath())?.startsWith("@cloudgear/") ?? false);

// What a symbol stands for: a library export (package and declared name) or a local declaration.
function identity(symbol: MorphSymbol | undefined) {
  const decl = resolveAlias(symbol)?.getDeclarations()[0];
  if (!decl) return undefined;
  const file = decl.getSourceFile();
  const name = (decl as { getName?: () => string | undefined }).getName?.() ?? "";
  const owner = decl.getParent();
  const ownerName = owner && Node.isClassDeclaration(owner) ? (owner.getName() ?? "") : undefined;
  const pkg = packageOf(file.getFilePath());
  if (pkg?.startsWith("@cloudgear/")) return { package: pkg, name, kind: decl.getKindName(), ...(ownerName ? { owner: ownerName } : {}) };
  if (!isAppFile(file)) return undefined;
  return { file: rel(file.getFilePath()), name, kind: decl.getKindName(), ...(ownerName ? { owner: ownerName } : {}) };
}

const functionLike = (statement: Node): { name: string; node: Node }[] => {
  if (Node.isFunctionDeclaration(statement) && statement.getName()) return [{ name: statement.getName()!, node: statement }];
  if (!Node.isVariableStatement(statement)) return [];
  return statement.getDeclarations().flatMap((d) => {
    const init = d.getInitializer();
    return init && (Node.isArrowFunction(init) || Node.isFunctionExpression(init)) && Node.isIdentifier(d.getNameNode()) ? [{ name: d.getName(), node: init }] : [];
  });
};

fs.rmSync(out, { recursive: true, force: true });
let count = 0;
for (const [config, group] of groups) {
  const project = new Project(config ? { tsConfigFilePath: config, skipAddingFilesFromTsConfig: true } : {});
  for (const file of group) project.addSourceFileAtPath(file);
  project.resolveSourceFileDependencies();
  for (const file of group) {
    const sf = project.getSourceFileOrThrow(file);
    const declarations: unknown[] = [];
    for (const statement of sf.getStatements()) {
      const named: { name: string; node: Node; kind: string }[] = [];
      if ((Node.isFunctionDeclaration(statement) || Node.isClassDeclaration(statement) || Node.isEnumDeclaration(statement)) && statement.getName()) named.push({ name: statement.getName()!, node: statement.getNameNode()!, kind: statement.getKindName() });
      if (Node.isVariableStatement(statement)) {
        for (const d of statement.getDeclarations()) if (Node.isIdentifier(d.getNameNode())) named.push({ name: d.getName(), node: d.getNameNode(), kind: "VariableDeclaration" });
      }
      for (const { name, node, kind } of named) {
        const refs = (node as unknown as { findReferencesAsNodes(): Node[] }).findReferencesAsNodes()
          .filter((n) => n !== node && !skipParent(n))
          .map((n) => ({ file: rel(n.getSourceFile().getFilePath()), at: byteOffset(n) }))
          .sort((a, b) => (a.file === b.file ? a.at - b.at : a.file < b.file ? -1 : 1));
        declarations.push({ name, kind, at: byteOffset(node), references: refs });
      }
    }
    // What the name of every property access resolves to: methods, fields, namespace members, `this.x`, `super.x`.
    const accesses: unknown[] = [];
    for (const node of sf.getDescendants()) {
      if (!Node.isPropertyAccessExpression(node)) continue;
      const nameNode = node.getNameNode();
      const target = identity(nameNode.getSymbol());
      if (target) accesses.push({ at: byteOffset(nameNode), ...target });
    }
    const calls: unknown[] = [];
    for (const node of sf.getDescendants()) {
      if (!Node.isNewExpression(node) && !Node.isCallExpression(node)) continue;
      const callee = node.getExpression();
      if (!Node.isIdentifier(callee) && !Node.isPropertyAccessExpression(callee)) continue;
      const target = identity(callee.getSymbol());
      if (target) calls.push({ at: byteOffset(node), new: Node.isNewExpression(node), ...target });
    }
    const env: Record<string, unknown> = {};
    for (const statement of sf.getStatements()) {
      for (const { name, node } of functionLike(statement)) env[name] = scanEnvUse(node, isAppFile, rel);
    }
    // Every function-like, by where it starts: methods, handlers and nested functions too.
    const envAll: Record<string, unknown> = {};
    for (const node of sf.getDescendants()) {
      if (Node.isFunctionDeclaration(node) || Node.isMethodDeclaration(node) || Node.isArrowFunction(node) || Node.isFunctionExpression(node)) {
        if (!node.getBody()) continue;
        envAll[String(byteOffset(node))] = scanEnvUse(node, isAppFile, rel);
      }
    }
    const target = path.join(out, `${rel(file)}.json`);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, `${JSON.stringify({ declarations, accesses, calls, env, envAll }, null, 1)}\n`);
    count++;
  }
}
console.log(`${count} files`);
