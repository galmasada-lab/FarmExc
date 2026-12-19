import type { MetadataRoute } from "next";
import { CATALOGUE } from "@/lib/catalogue";
import { COUNTRIES } from "@/lib/countries";
import { NAV } from "@/lib/nav";

// sitemap.xml for search engines: the main pages, every country page, every product page and
// every product × country page FAO has figures for (about 22,000 in all, under the 50,000-URL
// limit of one sitemap).
export const dynamic = "force-static";

const BASE = "https://www.farmexc.com";

export default function sitemap(): MetadataRoute.Sitemap {
  const urls: MetadataRoute.Sitemap = [];
  const add = (path: string, priority: number) => urls.push({ url: BASE + path, changeFrequency: "weekly", priority });
  for (const n of NAV) add(n.href, n.href === "/" ? 1 : 0.8);
  add("/products/", 0.9);
  for (const [c] of COUNTRIES) add(`/countries/?c=${c}`, 0.6);
  for (const it of CATALOGUE) {
    add(`/products/${it.slug}/`, 0.8);
    for (const c of it.countries) add(`/products/${it.slug}/?c=${c}`, 0.5);
  }
  return urls;
}
