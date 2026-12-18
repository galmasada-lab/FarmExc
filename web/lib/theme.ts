export type Theme = "light" | "dark";
export const THEME_KEY = "farmexc-theme";

/**
 * The stored choice wins; otherwise the site is light (design direction C, chosen Dec 2026).
 * Dark is opt-in through the theme toggle.
 */
export function resolveTheme(stored: string | null | undefined): Theme {
  return stored === "dark" ? "dark" : "light";
}

/**
 * Runs in <head> before first paint so the page never flashes the wrong theme. Kept as a string
 * because it is inlined; it mirrors resolveTheme (tested together in theme.test.ts).
 */
export const themeBootScript = `(function(){try{var s=localStorage.getItem(${JSON.stringify(THEME_KEY)});}catch(e){s=null}var t=s==="dark"?"dark":"light";var d=document.documentElement;d.classList.toggle("dark",t==="dark");d.style.colorScheme=t;})();`;
