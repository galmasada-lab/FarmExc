import { describe, expect, it } from "vitest";
import { THEME_KEY, resolveTheme, themeBootScript } from "./theme";

describe("resolveTheme", () => {
  it("prefers the stored choice", () => {
    expect(resolveTheme("light")).toBe("light");
    expect(resolveTheme("dark")).toBe("dark");
  });
  it("is light otherwise, whatever the system prefers", () => {
    expect(resolveTheme(null)).toBe("light");
    expect(resolveTheme(undefined)).toBe("light");
    expect(resolveTheme("purple")).toBe("light");
  });
});

describe("themeBootScript", () => {
  // Run the inline script against a fake DOM and check it agrees with resolveTheme.
  function run(stored: string | null, light: boolean, throws = false) {
    const classes = new Set<string>();
    const el = {
      classList: { toggle: (c: string, on: boolean) => (on ? classes.add(c) : classes.delete(c)) },
      style: { colorScheme: "" },
    };
    const env = {
      localStorage: {
        getItem: (k: string) => {
          if (throws) throw new Error("blocked");
          return k === THEME_KEY ? stored : null;
        },
      },
      window: { matchMedia: () => ({ matches: light }) },
      document: { documentElement: el },
    };
    new Function("localStorage", "window", "document", themeBootScript)(env.localStorage, env.window, env.document);
    return { dark: classes.has("dark"), scheme: el.style.colorScheme };
  }
  it.each([
    [null, false],
    [null, true],
    ["light", false],
    ["dark", true],
    ["junk", true],
  ] as const)("stored %s, system light %s", (stored, light) => {
    const want = resolveTheme(stored);
    expect(run(stored, light)).toEqual({ dark: want === "dark", scheme: want });
  });
  it("survives blocked storage", () => {
    expect(run("light", true, true)).toEqual({ dark: false, scheme: "light" });
  });
});
