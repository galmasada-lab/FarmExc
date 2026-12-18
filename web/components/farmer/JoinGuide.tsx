"use client";

import { useState } from "react";
import { GUIDES } from "@/lib/guide";

/** The "how to join" guide, in every language the assistant speaks. */
export function JoinGuide() {
  const [lang, setLang] = useState("en");
  const g = GUIDES.find((x) => x.lang === lang) ?? GUIDES[0]!;
  return (
    <div className="grid gap-4">
      <div role="group" aria-label="Language" className="flex flex-wrap gap-2">
        {GUIDES.map((x) => (
          <button
            key={x.lang}
            type="button"
            lang={x.lang}
            aria-pressed={x.lang === lang}
            onClick={() => setLang(x.lang)}
            className={`rounded-md border px-3 py-1.5 text-sm ${x.lang === lang ? "border-brand bg-raised font-semibold" : "border-line hover:bg-raised"}`}
          >
            {x.name}
          </button>
        ))}
      </div>
      <article lang={g.lang} dir={g.dir} className="rounded-xl border border-line bg-surface p-5 sm:p-6" data-testid="join-guide">
        <h2 className="text-xl font-semibold">{g.title}</h2>
        <p className="mt-1 text-muted">{g.intro}</p>
        <ol className="mt-4 space-y-3">
          {g.steps.map((s, i) => (
            <li key={i} className="flex gap-3">
              <span aria-hidden="true" className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full border border-line bg-raised font-mono text-sm font-semibold">
                {i + 1}
              </span>
              <span>{s}</span>
            </li>
          ))}
        </ol>
        <p className="mt-4 text-sm text-muted">{g.note}</p>
      </article>
    </div>
  );
}
