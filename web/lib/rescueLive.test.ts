import { describe, expect, it } from "vitest";
import { age, checkLot, formatTonnes, left, permillePct, type LotForm } from "./rescue";
import { RESCUE_WORDS, word } from "./rescueI18n";
import { LANGS } from "./regionsI18n";

const ok: LotForm = {
  product: "potato",
  variety: "",
  grade: "A",
  tonnes: "52",
  place: "Bogura cold store",
  country: "BD",
  lat: "24.85",
  lon: "89.37",
  storage: "cold",
  tempC: "8",
  harvestedOn: "2026-03-15",
  sellBy: "",
  floorPerKg: "",
};

describe("No Harvest Wasted: live record fields", () => {
  it("sends the record fields only when given", () => {
    expect(checkLot(ok, "2026-12-19").lot?.details).toBeUndefined();
    const { lot, problems } = checkLot(
      {
        ...ok,
        category: "non_standard",
        chainStage: "packhouse",
        region: " Bogura ",
        reason: "cosmetic_grade",
        recurrence: "yearly",
        seasonMonths: [12, 3],
      },
      "2026-12-19",
    );
    expect(problems).toEqual({});
    expect(lot?.details).toEqual({
      category: "non_standard",
      chainStage: "packhouse",
      region: "Bogura",
      reason: "cosmetic_grade",
      recurrence: "yearly",
      seasonMonths: [3, 12],
    });
    // Months only travel with a yearly surplus.
    expect(checkLot({ ...ok, recurrence: "once", seasonMonths: [3] }, "2026-12-19").lot?.details).toEqual({ recurrence: "once" });
    expect(checkLot({ ...ok, region: "x".repeat(81) }, "2026-12-19").problems.region).toBeTruthy();
    expect(checkLot({ ...ok, reasonNote: "x".repeat(201) }, "2026-12-19").problems.reasonNote).toBeTruthy();
  });
  it("shows ages and time left in the largest whole unit", () => {
    expect(age(0)).toEqual({ n: 0, unit: "min" });
    expect(age(59)).toEqual({ n: 59, unit: "min" });
    expect(age(60 * 30)).toEqual({ n: 30, unit: "h" });
    expect(age(60 * 72)).toEqual({ n: 3, unit: "d" });
    expect(left(36)).toEqual({ n: 36, unit: "h" });
    expect(left(24 * 24 + 18)).toEqual({ n: 24, unit: "d" });
    expect(formatTonnes(803827)).toBe("803,827 t");
    expect(permillePct(75)).toBe("7.5%");
  });
});

describe("No Harvest Wasted words", () => {
  const keys = Object.keys(RESCUE_WORDS.en).sort();
  it.each(LANGS.map((l) => l.lang))("%s has every word, with the same placeholders", (lang) => {
    const w = RESCUE_WORDS[lang] as Record<string, string>;
    expect(Object.keys(w).sort()).toEqual(keys);
    for (const k of keys) {
      expect(w[k]!.trim(), k).not.toBe("");
      const ph = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort();
      expect(ph(w[k]!), `${lang}.${k}`).toEqual(ph((RESCUE_WORDS.en as Record<string, string>)[k]!));
    }
  });
  it("has a word for every status, reason, verdict and route basis the server sends", () => {
    const w = RESCUE_WORDS.he;
    for (const k of [
      "st_live",
      "st_urgent",
      "st_expiring",
      "st_expired",
      "st_stale",
      "v_viable",
      "v_marginal",
      "v_not_viable",
      "b_rate_table",
      "b_live_quote",
      "b_distance_estimate",
      "b_unknown",
      "r_freight_not_on_file",
      "r_no_route",
      "r_corridor_blocked",
      "r_air_only",
      "r_shelf_life_too_short",
      "r_no_margin",
      "r_price_not_higher",
      "r_tight_time",
      "r_thin_margin",
      "r_no_price",
      "r_corridor_flagged",
      "sh_frozen",
      "sh_dried",
      "sh_canned",
      "sh_concentrate",
      "sh_shelf_stable",
      "sh_milled",
      "sh_industrial",
      "sh_feed",
      "sh_fresh",
      "ls_listed",
      "ls_paused",
      "ls_sold",
      "ls_withdrawn",
      "ls_expired",
    ])
      expect(word(w, k), k).not.toBe(k);
  });
});
