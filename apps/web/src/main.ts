import "$packages/design-system/tokens.css";
import "./app.css";
import { mount } from "svelte";
import App from "./App.svelte";
import { applyTheme, currentTheme } from "./lib/theme";
import { locale } from "./lib/i18n.svelte";

applyTheme(currentTheme());
document.documentElement.lang = locale.lang;
mount(App, { target: document.getElementById("app")! });
