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
        up: v("up"),
        down: v("down"),
        sim: v("sim"),
        "sim-fg": v("sim-fg"),
      },
      fontFamily: {
        sans: ['"Inter Variable"', "system-ui", "sans-serif"],
        mono: ['"JetBrains Mono Variable"', "ui-monospace", "monospace"],
      },
      maxWidth: { page: "88rem" },
    },
  },
  plugins: [],
};

export default config;
