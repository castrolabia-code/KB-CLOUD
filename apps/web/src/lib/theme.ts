export type Theme = "auto" | "light" | "dark";

export function currentTheme(): Theme {
  const t = localStorage.getItem("kb.theme");
  return t === "light" || t === "dark" ? t : "auto";
}

export function applyTheme(t: Theme) {
  if (t === "auto") {
    document.documentElement.removeAttribute("data-theme");
    localStorage.removeItem("kb.theme");
  } else {
    document.documentElement.setAttribute("data-theme", t);
    localStorage.setItem("kb.theme", t);
  }
}
