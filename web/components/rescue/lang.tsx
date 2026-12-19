"use client";

import { createContext, useContext } from "react";
import type { Lang } from "@/lib/guide";
import { RESCUE_WORDS, type RescueWords } from "@/lib/rescueI18n";

/** The reader's language on the No Harvest Wasted page (chosen with the page's language picker). */
export const RescueLang = createContext<{
  lang: Lang;
  dir: "ltr" | "rtl";
  w: RescueWords;
}>({ lang: "en", dir: "ltr", w: RESCUE_WORDS.en });

export const useRescueWords = () => useContext(RescueLang);
