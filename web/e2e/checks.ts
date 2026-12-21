import AxeBuilder from "@axe-core/playwright";
import { expect, type Page } from "@playwright/test";

/** Widths every screen is checked at (PROGRESS.md Phase 3). */
export const WIDTHS = [375, 768, 1280, 1920] as const;

/** Screens of the site. Every new page is added here so the shared checks cover it. */
export const PAGES = [
  { name: "home", path: "/" },
  { name: "markets", path: "/markets/" },
  { name: "settlement", path: "/markets/settlement/" },
  { name: "stocks", path: "/markets/stocks/" },
  { name: "official", path: "/markets/official/" },
  { name: "rules", path: "/markets/rules/" },
  { name: "minimum-price", path: "/markets/minimum-price/" },
  { name: "basis", path: "/markets/basis/" },
  { name: "food-index", path: "/food-index/" },
  { name: "countries", path: "/countries/" },
  { name: "country", path: "/countries/?c=BD" },
  { name: "start", path: "/start/" },
  { name: "trade", path: "/trade/" },
  { name: "portfolio", path: "/portfolio/" },
  { name: "join", path: "/join/" },
  { name: "data", path: "/data/" },
  { name: "fees", path: "/fees/" },
  { name: "landed-cost", path: "/landed-cost/" },
  { name: "deals", path: "/deals/" },
  { name: "suppliers", path: "/suppliers/" },
  { name: "simulation", path: "/simulation/" },
  { name: "admin", path: "/admin/" },
  { name: "rescue", path: "/rescue/" },
  { name: "board", path: "/board/" },
  { name: "land", path: "/land/" },
  { name: "inputs", path: "/inputs/" },
  { name: "contract", path: "/contracts/standard/" },
  { name: "developers", path: "/developers/" },
  { name: "weather", path: "/weather/" },
  { name: "farmers", path: "/farmers/" },
  { name: "farmers-org", path: "/farmers/org/" },
  { name: "farmers-guide", path: "/farmers/guide/" },
  { name: "not-found", path: "/no-such-page/" },
] as const;

export async function setTheme(page: Page, theme: "light" | "dark") {
  await page.addInitScript((t) => {
    try {
      localStorage.setItem("farmexc-theme", t);
    } catch {}
  }, theme);
}

export async function open(page: Page, path: string, width: number) {
  await page.setViewportSize({ width, height: 900 });
  // The test server sends the production Content-Security-Policy (deploy/caddy-common.caddy);
  // anything it blocks (an inline handler, a third-party request) is a broken page in production.
  await page.addInitScript(() => {
    const w = window as unknown as { __csp?: string[] };
    w.__csp = [];
    document.addEventListener("securitypolicyviolation", (e) => w.__csp!.push(`${e.violatedDirective} ${e.blockedURI}`));
  });
  await page.goto(path);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { __csp?: string[] }).__csp ?? [])).toEqual([]);
}

/** The simulation banner is on screen (not just in the DOM). */
export async function expectBannerOnScreen(page: Page) {
  const banner = page.getByTestId("sim-banner");
  await expect(banner).toBeVisible();
  await expect(banner).toContainText(/simulated market/i);
  await expect(banner).toBeInViewport({ ratio: 1 });
}

/**
 * Layout problems a reviewer would notice: horizontal page scroll, elements sticking out past the
 * viewport, text clipped by its container, and visible controls or headings overlapping each other.
 */
export async function layoutProblems(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const problems: string[] = [];
    const vw = document.documentElement.clientWidth;
    const sw = document.scrollingElement?.scrollWidth ?? 0;
    if (sw > vw) problems.push(`page scrolls horizontally: ${sw}px content in ${vw}px viewport`);

    const describe = (el: Element) => {
      const id = el.id ? `#${el.id}` : "";
      const text = (el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 40);
      return `<${el.tagName.toLowerCase()}${id}> "${text}"`;
    };
    const insideClosedDetails = (el: Element) => {
      const d = el.parentElement?.closest("details");
      return !!d && !d.open && !el.closest("summary");
    };
    const visible = (el: Element) => {
      if (insideClosedDetails(el)) return false;
      const s = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      return s.visibility !== "hidden" && s.display !== "none" && r.width > 0 && r.height > 0 && !el.closest(".sr-only");
    };

    // Content inside a horizontal scroller (a table or ticker that scrolls on its own) does not
    // stick out of the page as long as the scroller itself fits; the scroller is checked as usual.
    const inScroller = (el: Element) => {
      for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
        if (["auto", "scroll"].includes(getComputedStyle(a).overflowX)) return true;
      }
      return false;
    };

    for (const el of Array.from(document.body.querySelectorAll("*"))) {
      if (!visible(el)) continue;
      const r = el.getBoundingClientRect();
      if ((r.right > vw + 1 || r.left < -1) && !inScroller(el)) {
        // Only report the outermost offender.
        const p = el.parentElement?.getBoundingClientRect();
        if (!p || p.right <= vw + 1) problems.push(`sticks out of the viewport (${Math.round(r.left)}..${Math.round(r.right)} of ${vw}): ${describe(el)}`);
      }
      const s = getComputedStyle(el);
      const clips = ["hidden", "clip"].includes(s.overflowX) || ["hidden", "clip"].includes(s.overflowY);
      if (clips && el.childNodes.length && (el.textContent ?? "").trim()) {
        if (el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1) {
          if (s.textOverflow !== "ellipsis") problems.push(`text clipped by its container: ${describe(el)}`);
        }
      }
    }

    const pinned = (el: Element): Element | null => {
      for (let a: Element | null = el; a && a !== document.body; a = a.parentElement) {
        if (["sticky", "fixed"].includes(getComputedStyle(a).position)) return a;
      }
      return null;
    };
    const items = Array.from(document.body.querySelectorAll("a, button, input, select, textarea, summary, h1, h2, h3, [role=note]")).filter(visible);
    for (let i = 0; i < items.length; i++) {
      for (let j = i + 1; j < items.length; j++) {
        const a = items[i]!;
        const b = items[j]!;
        if (a.contains(b) || b.contains(a)) continue;
        // A sticky or fixed header legitimately covers content scrolled beneath it; overlaps inside
        // the header itself, or between page elements, are still reported.
        if (pinned(a) !== pinned(b)) continue;
        const ra = a.getBoundingClientRect();
        const rb = b.getBoundingClientRect();
        const w = Math.min(ra.right, rb.right) - Math.max(ra.left, rb.left);
        const h = Math.min(ra.bottom, rb.bottom) - Math.max(ra.top, rb.top);
        if (w > 2 && h > 2) problems.push(`overlap: ${describe(a)} and ${describe(b)}`);
      }
    }
    return problems;
  });
}

export async function axeViolations(page: Page) {
  const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "best-practice"]).analyze();
  return r.violations.map((v) => `${v.id} (${v.impact}): ${v.help} — ${v.nodes.map((n) => n.target.join(" ")).slice(0, 3).join(", ")}`);
}
