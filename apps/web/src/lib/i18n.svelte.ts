// Minimal i18n over the shared catalogs in packages/i18n (es is the source
// language). Missing keys fall back to Spanish, then to the key itself so a
// gap is visible instead of silently blank.
import es from "$packages/i18n/locales/es.json";
import en from "$packages/i18n/locales/en.json";
import pt from "$packages/i18n/locales/pt.json";

type Catalog = { [k: string]: string | Catalog };
export const languages = { es: "Español", en: "English", pt: "Português" } as const;
export type Lang = keyof typeof languages;
const catalogs: Record<Lang, Catalog> = { es, en, pt };

function detect(): Lang {
  const saved = localStorage.getItem("kb.lang");
  if (saved && saved in languages) return saved as Lang;
  const nav = navigator.language.slice(0, 2);
  return (nav in languages ? nav : "es") as Lang;
}

export const locale = $state({ lang: detect() });

export function setLang(l: Lang) {
  locale.lang = l;
  localStorage.setItem("kb.lang", l);
  document.documentElement.lang = l;
}

// Keys are dotted paths; a segment may itself contain dots (error codes such
// as "storage.overlap"), so the longest direct match wins at each level.
function lookup(node: Catalog, key: string): string | undefined {
  const direct = node[key];
  if (typeof direct === "string") return direct;
  const i = key.indexOf(".");
  if (i < 0) return undefined;
  const child = node[key.slice(0, i)];
  return typeof child === "object" ? lookup(child, key.slice(i + 1)) : undefined;
}

/** Translates a key; {name} placeholders are replaced from vars. */
export function t(key: string, vars?: Record<string, string | number>): string {
  let s = lookup(catalogs[locale.lang], key) ?? lookup(catalogs.es, key) ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return s;
}

/** Translates an API error code through errors.*. */
export function tError(e: unknown): string {
  const code = (e as { code?: string })?.code;
  return code ? t("errors." + code) : t("errors.service_unavailable");
}
