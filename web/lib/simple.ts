/**
 * The simple farmer view hides the exchange (Markets, Trade, Portfolio) and keeps selling, prices
 * and weather. The choice is stored on the device; a farmer who signs in gets it switched on
 * unless they turned it off before.
 */
export const SIMPLE_KEY = "farmexc-simple";

export function readSimple(): boolean | null {
  try {
    const v = localStorage.getItem(SIMPLE_KEY);
    return v === "1" ? true : v === "0" ? false : null;
  } catch {
    return null;
  }
}

export function setSimple(on: boolean): void {
  try {
    localStorage.setItem(SIMPLE_KEY, on ? "1" : "0");
  } catch {
    /* private mode: still apply for this page */
  }
  applySimple(on);
}

export function applySimple(on: boolean): void {
  document.documentElement.toggleAttribute("data-simple", on);
}

/** Runs in <head> before first paint, like the theme script, so the exchange links never flash. */
export const simpleBootScript = `(function(){try{if(localStorage.getItem(${JSON.stringify(SIMPLE_KEY)})==="1")document.documentElement.setAttribute("data-simple","")}catch(e){}})();`;
