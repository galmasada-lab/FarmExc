import data from "@/data/products/catalogue.json";
import type { Lang } from "./guide";
import { GROUP_ORDER, type ProductGroup } from "./productsI18n";

// The FarmExc product catalogue: every FAOSTAT crop and livestock item with data since 2020
// (data/products/items.psv, built into catalogue.json by scripts/catalogue.py). Import it from
// server components only (pages, sitemap): it lists ~22,000 producing countries, too much for a
// browser bundle. Client components get the slice they need as props.

export interface CatalogueItem {
  /** FAOSTAT item code. */
  code: number;
  /** URL segment: /products/{slug}/ */
  slug: string;
  group: ProductGroup;
  names: Record<Lang, string>;
  /** FAO's official English item name. */
  fao: string;
  cpc: string;
  /** Live animals: FAO counts head, not tonnes. */
  animals: boolean;
  /** ISO alpha-2 codes of the countries FAO lists as producers since 2020, largest first. */
  countries: string[];
}

export const CATALOGUE = (data as { items: CatalogueItem[] }).items;

export const bySlug = (slug: string) => CATALOGUE.find((i) => i.slug === slug);

/** The catalogue grouped for the index page, in GROUP_ORDER. */
export function grouped(): { group: ProductGroup; items: CatalogueItem[] }[] {
  return GROUP_ORDER.map((group) => ({ group, items: CATALOGUE.filter((i) => i.group === group) })).filter((g) => g.items.length > 0);
}

/** The light entry a client component needs: no country list. */
export type ItemRef = Omit<CatalogueItem, "countries">;
export const ref = ({ countries: _c, ...r }: CatalogueItem): ItemRef => r;
