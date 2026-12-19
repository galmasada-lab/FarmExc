"use client";

import { useState } from "react";
import type { ItemRef } from "@/lib/catalogue";
import { PWORDS, type ProductGroup } from "@/lib/productsI18n";
import { fill } from "@/lib/regionsI18n";
import { LangPicker, useLang } from "@/components/regions/LangPicker";

type Entry = ItemRef & { n: number };

/** Lower case without accents, for matching a search in any of the 7 languages. */
export const fold = (s: string) =>
  s
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();

export function matches(e: ItemRef, q: string): boolean {
  const f = fold(q.trim());
  if (!f) return true;
  return [...Object.values(e.names), e.fao, e.slug].some((n) => fold(n).includes(f));
}

/** /products/: every product by group, with a search over the names in all 7 languages. */
export function ProductIndex({ groups, total }: { groups: { group: ProductGroup; items: Entry[] }[]; total: number }) {
  const { lang, dir, w, setLang } = useLang();
  const p = PWORDS[lang];
  const [q, setQ] = useState("");
  const shown = groups.map((g) => ({ ...g, items: g.items.filter((e) => matches(e, q)) })).filter((g) => g.items.length > 0);
  return (
    <div lang={lang} dir={dir} className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="max-w-3xl">
          <h1 className="font-display text-3xl font-bold tracking-tight sm:text-4xl">{p.pTitle}</h1>
          <p className="mt-3 text-muted">{fill(p.pIntro, { n: total })}</p>
        </div>
        <LangPicker lang={lang} setLang={setLang} label={w.language} />
      </div>
      <div>
        <label htmlFor="product-search" className="text-sm font-medium">
          {p.pSearch}
        </label>
        <input
          id="product-search"
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          className="mt-1 block w-full max-w-md rounded-md border border-line bg-bg px-3 py-2 text-sm"
          data-testid="product-search"
        />
      </div>
      {shown.map((g) => (
        <section key={g.group} aria-labelledby={`pg-${g.group}`} className="rounded-xl border border-line bg-surface p-4">
          <h2 id={`pg-${g.group}`} className="text-lg font-semibold">
            {p.pGroup[g.group]} <span className="text-sm font-normal text-muted">({g.items.length})</span>
          </h2>
          <ul className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4" data-testid={`pg-list-${g.group}`}>
            {g.items.map((e) => (
              <li key={e.code}>
                <a href={`/products/${e.slug}/`} className="block rounded-lg border border-line p-3 hover:bg-raised">
                  <span className="font-semibold">{e.names[lang] ?? e.names.en}</span>
                  <span className="block text-xs text-muted">{fill(p.pCountries, { n: e.n })}</span>
                </a>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
