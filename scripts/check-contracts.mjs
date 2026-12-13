#!/usr/bin/env node
// Verifies that API error codes are consistent across:
//   - the Go server (apps/server/internal/apierr/apierr.go)
//   - the OpenAPI contract (packages/api-contracts/openapi.yaml, ErrorCode enum)
//   - every i18n catalog (packages/i18n/locales/*.json, keys errors.<code>)
// and that all catalogs have exactly the same keys. No dependencies.
import { readFileSync, readdirSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const problems = [];

const goSrc = readFileSync(join(root, "apps/server/internal/apierr/apierr.go"), "utf8");
const goCodes = new Set([...goSrc.matchAll(/^\s*\w+\s+Code\s*=\s*"([^"]+)"/gm)].map((m) => m[1]));

const yaml = readFileSync(join(root, "packages/api-contracts/openapi.yaml"), "utf8");
const enumBlock = yaml.split(/\n    ErrorCode:\n/)[1]?.split(/\n    \w+:\n/)[0] ?? "";
const apiCodes = new Set([...enumBlock.matchAll(/^\s+- ([\w.]+)$/gm)].map((m) => m[1]));

const diff = (a, b) => [...a].filter((x) => !b.has(x));
for (const c of diff(goCodes, apiCodes)) problems.push(`code "${c}" defined in Go but missing from OpenAPI ErrorCode enum`);
for (const c of diff(apiCodes, goCodes)) problems.push(`code "${c}" in OpenAPI enum but not defined in Go`);
if (goCodes.size === 0) problems.push("no Go error codes found (parser broken?)");

const flatten = (obj, prefix = "") =>
  Object.entries(obj).flatMap(([k, v]) =>
    v && typeof v === "object" && !(prefix === "" && k === "errors") ? flatten(v, prefix + k + ".") : [[prefix + k, v]],
  );

const localesDir = join(root, "packages/i18n/locales");
const catalogs = Object.fromEntries(
  readdirSync(localesDir).filter((f) => f.endsWith(".json")).map((f) => [f.replace(".json", ""), JSON.parse(readFileSync(join(localesDir, f), "utf8"))]),
);
for (const required of ["es", "en", "pt"]) if (!catalogs[required]) problems.push(`missing catalog ${required}.json`);

const keysOf = (cat) => {
  const keys = new Set();
  for (const [k, v] of flatten(cat)) {
    if (k === "errors") for (const ek of Object.keys(v)) keys.add("errors." + ek);
    else keys.add(k);
  }
  return keys;
};
const ref = keysOf(catalogs.es ?? {});
for (const [lang, cat] of Object.entries(catalogs)) {
  const keys = keysOf(cat);
  for (const k of diff(ref, keys)) problems.push(`${lang}: missing key ${k}`);
  for (const k of diff(keys, ref)) problems.push(`${lang}: extra key ${k} (not in es)`);
  for (const c of apiCodes) if (!keys.has("errors." + c)) problems.push(`${lang}: no translation for error code ${c}`);
  for (const [k, v] of flatten(cat)) if (typeof v === "string" && v.trim() === "") problems.push(`${lang}: empty string at ${k}`);
}

// Every literal key used by the web panel must exist in the reference catalog
// (dynamic keys such as t("roles." + r) are covered by the enums above).
const webSrc = join(root, "apps/web/src");
const walk = (d) => readdirSync(d, { withFileTypes: true }).flatMap((e) =>
  e.isDirectory() ? walk(join(d, e.name)) : /\.(svelte|ts)$/.test(e.name) ? [join(d, e.name)] : []);
let webKeys = 0;
try {
  for (const f of walk(webSrc)) {
    for (const m of readFileSync(f, "utf8").matchAll(/\bt\("([A-Za-z0-9_.]+)"\s*[,)]/g)) {
      webKeys++;
      if (!ref.has(m[1])) problems.push(`${f.slice(root.length + 1)}: unknown i18n key ${m[1]}`);
    }
  }
} catch (e) {
  if (e.code !== "ENOENT") throw e;
}

// Same for the WPF apps (admin, Windows client) and their shared library: XAML bindings {Binding [key], …} and Loc.T("key") / Log, Step, LogAndReturn("key") in C#.
const wpfSrcs = ["apps/server-admin", "apps/windows", "packages/dotnet/KbCloud.Wpf"].map((d) => join(root, d));
const walkAdmin = (d) => readdirSync(d, { withFileTypes: true }).flatMap((e) =>
  e.isDirectory() ? (["bin", "obj"].includes(e.name) ? [] : walkAdmin(join(d, e.name))) : /\.(xaml|cs)$/.test(e.name) ? [join(d, e.name)] : []);
let adminKeys = 0;
for (const adminSrc of wpfSrcs) try {
  for (const f of walkAdmin(adminSrc)) {
    const text = readFileSync(f, "utf8");
    for (const m of [...text.matchAll(/Binding \[([A-Za-z0-9_.]+)\]/g), ...text.matchAll(/\b(?:Loc\.T|Log|Step|LogAndReturn)\("([A-Za-z0-9_.]+)"\s*[,)]/g)]) {
      adminKeys++;
      if (!ref.has(m[1])) problems.push(`${f.slice(root.length + 1)}: unknown i18n key ${m[1]}`);
    }
    for (const m of text.matchAll(/\bLoc\.Error\("([A-Za-z0-9_.]+)"\)/g)) {
      if (!apiCodes.has(m[1])) problems.push(`${f.slice(root.length + 1)}: unknown error code ${m[1]}`);
    }
  }
} catch (e) {
  if (e.code !== "ENOENT") throw e;
}

// Same for the Android app (Kotlin): t("key") and t("key", "name" to …).
const androidSrc = join(root, "apps/android/app/src");
const walkKt = (d) => readdirSync(d, { withFileTypes: true }).flatMap((e) =>
  e.isDirectory() ? (e.name === "build" ? [] : walkKt(join(d, e.name))) : /\.kt$/.test(e.name) ? [join(d, e.name)] : []);
let androidKeys = 0;
try {
  for (const f of walkKt(androidSrc)) {
    for (const m of readFileSync(f, "utf8").matchAll(/\bt\("([A-Za-z0-9_.]+)"\s*[,)]/g)) {
      androidKeys++;
      if (!ref.has(m[1])) problems.push(`${f.slice(root.length + 1)}: unknown i18n key ${m[1]}`);
    }
  }
} catch (e) {
  if (e.code !== "ENOENT") throw e;
}

if (problems.length) {
  console.error("Contract check FAILED:\n  - " + problems.join("\n  - "));
  process.exit(1);
}
console.log(`Contract check OK: ${goCodes.size} error codes, ${Object.keys(catalogs).length} catalogs × ${ref.size} keys, ${webKeys} web + ${adminKeys} WPF + ${androidKeys} Android key uses.`);
