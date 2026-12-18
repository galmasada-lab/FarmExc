import type { Config } from "tailwindcss";

// Colours are CSS variables (app/globals.css) so light and dark themes share one set of classes.
const v = (name: string) => `rgb(var(--${name}) / <alpha-value>)`;

const config: Config = {
  content: ["./app/**/*.{ts,tsx}", "./components/**/*.{ts,tsx}"],
  darkMode: "class",
  theme: {
    extend: {
      colors: {
        bg: v("bg"),
        surface: v("surface"),
        raised: v("raised"),
        line: v("line"),
        fg: v("fg"),
        muted: v("muted"),
        brand: v("brand"),
        "brand-fg": v("brand-fg"),
        "brand-soft": v("brand-soft"),
        ink: v("ink"),
        "ink-fg": v("ink-fg"),
        "ink-muted": v("ink-muted"),
        "ink-up": v("ink-up"),
        "ink-down": v("ink-down"),
        up: v("up"),
        down: v("down"),
        sim: v("sim"),
        "sim-fg": v("sim-fg"),
        "heat-up-1": v("heat-up-1"),
        "heat-up-2": v("heat-up-2"),
        "heat-up-3": v("heat-up-3"),
        "heat-down-1": v("heat-down-1"),
        "heat-down-2": v("heat-down-2"),
        "heat-down-3": v("heat-down-3"),
      },
      fontFamily: {
        sans: ['"Inter Variable"', "system-ui", "sans-serif"],
        display: ['"Space Grotesk Variable"', '"Inter Variable"', "system-ui", "sans-serif"],
        mono: ['"JetBrains Mono Variable"', "ui-monospace", "monospace"],
      },
      maxWidth: { page: "88rem" },
    },
  },
  plugins: [],
};

export default config;
