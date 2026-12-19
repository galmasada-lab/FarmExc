"use client";

import { useCallback, useEffect, useState } from "react";
import type { Lang } from "@/lib/guide";
import { LANG_KEY, LANGS, pickLang, WORDS, type Words } from "@/lib/regionsI18n";

/** The reader's language for the food index and country pages, remembered in this browser. */
export function useLang(): { lang: Lang; dir: "ltr" | "rtl"; w: Words; setLang: (l: Lang) => void } {
  const [lang, setLangState] = useState<Lang>("en");
  useEffect(() => {
    let saved: string | null = null;
    try {
      saved = localStorage.getItem(LANG_KEY);
    } catch {}
    const q = new URLSearchParams(window.location.search).get("lang");
    const l = pickLang(q, saved, navigator.languages ?? []);
    setLangState(l);
    if (q) {
      try {
        localStorage.setItem(LANG_KEY, l); // a shared ?lang= link keeps its language on the next page
      } catch {}
    }
  }, []);
  const setLang = useCallback((l: Lang) => {
    setLangState(l);
    try {
      localStorage.setItem(LANG_KEY, l);
    } catch {}
  }, []);
  const dir = LANGS.find((l) => l.lang === lang)?.dir ?? "ltr";
  return { lang, dir, w: WORDS[lang], setLang };
}

export function LangPicker({ lang, setLang, label }: { lang: Lang; setLang: (l: Lang) => void; label: string }) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5" data-testid="lang-picker">
      {LANGS.map((l) => (
        <button
          key={l.lang}
          type="button"
          lang={l.lang}
          aria-pressed={l.lang === lang}
          onClick={() => setLang(l.lang)}
          className={`rounded-md border px-2.5 py-1 text-sm ${l.lang === lang ? "border-brand bg-raised font-semibold" : "border-line text-muted hover:bg-raised hover:text-fg"}`}
        >
          {l.name}
        </button>
      ))}
    </div>
  );
}
