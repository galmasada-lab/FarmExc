export type Theme = "light" | "dark";
export const THEME_KEY = "farmexc-theme";

/** The stored choice wins; otherwise follow the system. Anything unexpected falls back to dark. */
export function resolveTheme(stored: string | null | undefined, systemPrefersLight: boolean): Theme {
  if (stored === "light" || stored === "dark") return stored;
  return systemPrefersLight ? "light" : "dark";
}

/**
 * Runs in <head> before first paint so the page never flashes the wrong theme. Kept as a string
 * because it is inlined; it mirrors resolveTheme (tested together in theme.test.ts).
 */
export const themeBootScript = `(function(){try{var s=localStorage.getItem(${JSON.stringify(THEME_KEY)});}catch(e){s=null}var l=window.matchMedia&&window.matchMedia("(prefers-color-scheme: light)").matches;var t=(s==="light"||s==="dark")?s:(l?"light":"dark");var d=document.documentElement;d.classList.toggle("dark",t==="dark");d.style.colorScheme=t;})();`;
