"use client";

import { useEffect, useState } from "react";
import { getLanguages, type Dataset, type Language } from "@/lib/agdata";

/** The African languages with open speech and text data, for the coming multilingual assistant. */
export function Languages() {
  const [data, setData] = useState<{ languages: Language[]; datasets: Dataset[] } | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    getLanguages()
      .then(setData)
      .catch(() => setFailed(true));
  }, []);

  if (failed) return null;
  if (!data) return <p className="text-sm text-muted">Loading languages…</p>;
  return (
    <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="lang-h" data-testid="wx-languages">
      <h2 id="lang-h" className="text-lg font-semibold">
        {data.languages.length} African languages for the FarmExc assistant
      </h2>
      <p className="mt-1 text-sm text-muted">
        Open speech and text collections, funded with the Gates Foundation and Google.org through Masakhane, Google Research (WAXAL) and African universities, will let
        farmers speak to FarmExc and hear answers in their own language. The assistant is being built; these are the languages it starts from.
      </p>
      <ul className="mt-3 flex flex-wrap gap-2">
        {data.languages.map((l) => (
          <li key={l.code} className="rounded-full border border-line px-2.5 py-0.5 text-xs" title={`${l.speech ? "speech" : ""}${l.speech && l.text ? " and " : ""}${l.text ? "text" : ""}`}>
            {l.name}
            <span className="sr-only">: {[l.speech && "speech", l.text && "text"].filter(Boolean).join(" and ")}</span>
          </li>
        ))}
      </ul>
      <ul className="mt-3 space-y-1 text-xs text-muted">
        {data.datasets.map((d) => (
          <li key={d.id}>
            <a href={d.url} className="underline underline-offset-2 hover:no-underline" rel="noopener noreferrer" target="_blank">
              {d.name}
            </a>{" "}
            · {d.license}
            {d.commercialOk ? "" : " · research use only"}
          </li>
        ))}
      </ul>
    </section>
  );
}
