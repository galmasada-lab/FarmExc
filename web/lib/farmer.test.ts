import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import { INVITE_RE, chat, claimInvite, enroll, farmerSignIn, kgLabel, monthLabel, nextMonths, normalizePhone, parseEnrollList, sendCode } from "./farmer";

const src = (p: string) => readFileSync(new URL(`../../server/${p}`, import.meta.url), "utf8");

describe("rules shared with the server", () => {
  it("phone and invite-code patterns are the server's", () => {
    const go = src("internal/onboard/onboard.go");
    expect(/phoneRe\s+=\s+regexp\.MustCompile\(`([^`]+)`\)/.exec(go)?.[1]).toBe("^\\+[1-9][0-9]{7,14}$");
    const inv = src("internal/onboard/invite.go");
    expect(/codeRe\s+=\s+regexp\.MustCompile\(`([^`]+)`\)/.exec(inv)?.[1]).toBe(INVITE_RE.source);
  });
});

describe("helpers", () => {
  it("normalizes phone numbers like the server", () => {
    expect(normalizePhone("+254 712-345 678")).toBe("+254712345678");
    expect(normalizePhone("00254712345678")).toBe("+254712345678");
    expect(normalizePhone("0712345678")).toBeNull();
    expect(normalizePhone("+0123456789")).toBeNull();
  });
  it("formats months and quantities", () => {
    expect(monthLabel("2027-03")).toBe("March 2027");
    expect(kgLabel(2500)).toBe("2.5 t");
    expect(kgLabel(500)).toBe("500 kg");
    expect(nextMonths(new Date(Date.UTC(2026, 11, 18)))).toHaveLength(12);
    expect(nextMonths(new Date(Date.UTC(2026, 11, 18)))[1]).toBe("2027-01");
  });
  it("reads a pasted member list, comma or tab separated, skipping a header", () => {
    const rows = parseEnrollList('phone,name,village,crop\n+254711000001, Amina, Molo, potatoes\n\n+254711000002\tJuma\tElburgon\tmaize\t-0.3\t35.8\n');
    expect(rows).toEqual([
      { phone: "+254711000001", name: "Amina", village: "Molo", crop: "potatoes", lat: "", lon: "" },
      { phone: "+254711000002", name: "Juma", village: "Elburgon", crop: "maize", lat: "-0.3", lon: "35.8" },
    ]);
  });
});

describe("API calls", () => {
  const ok = (data: unknown) => vi.fn(async () => new Response(JSON.stringify({ mode: "simulation", data }), { status: 200 }));
  const sent = (f: ReturnType<typeof ok>) => f.mock.calls[0] as unknown as [string, RequestInit];
  it("sends the right requests", async () => {
    let f = ok({ sent: false, demoCode: "123456" });
    expect(await sendCode("+254712345678", "sw", f)).toEqual({ sent: false, demoCode: "123456" });
    expect(sent(f)[0]).toBe("/api/v1/farmer/code");
    expect(JSON.parse(String(sent(f)[1].body))).toEqual({ phone: "+254712345678", lang: "sw" });
    f = ok({ token: "t", account: "f-0123456789ab", role: "trader", expires: "2026-12-18T22:00:00Z" });
    await farmerSignIn("+254712345678", "123456", "", f);
    expect(JSON.parse(String(sent(f)[1].body))).toEqual({ phone: "+254712345678", code: "123456" });
    f = ok({ text: "hi", ladder: {} });
    await chat("tok", "20 t", f);
    expect((sent(f)[1].headers as Record<string, string>).Authorization).toBe("Bearer tok");
    f = ok({ code: "abcd2345", orgName: "Molo" });
    await claimInvite("tok", "abcd2345", f);
    expect(sent(f)[0]).toBe("/api/v1/farmer/invite");
    f = ok({ results: [], counts: {} });
    await enroll("tok", [{ phone: "+254711000001", name: "", village: "", crop: "", lat: "", lon: "" }], f);
    expect(sent(f)[0]).toBe("/api/v1/org/farmers");
  });
});

describe("guide and invite message in every language", () => {
  it("covers exactly the assistant's languages, each complete", async () => {
    const { GUIDES, inviteMessage } = await import("./guide");
    const go = src("internal/onboard/i18n.go");
    const langs = /var Langs = \[\]string\{([^}]+)\}/.exec(go)?.[1]?.split(",").map((s) => s.trim().replace(/"/g, ""));
    expect(GUIDES.map((g) => g.lang).sort()).toEqual([...(langs ?? [])].sort());
    for (const g of GUIDES) {
      expect(g.steps, g.lang).toHaveLength(5);
      expect(g.invite, g.lang).toContain("{org}");
      expect(g.invite, g.lang).toContain("{link}");
      expect(g.inviteWa, g.lang).toContain("{wa}");
      expect(g.dir).toBe(g.lang === "he" || g.lang === "ar" ? "rtl" : "ltr");
    }
    const m = inviteMessage(GUIDES[0]!, "Molo Co-op", "https://farmexc.com/farmers/?i=k7m2q9xd", "https://wa.me/447700900123?text=JOIN+k7m2q9xd");
    expect(m).toContain("Molo Co-op invites you");
    expect(m).toContain("Or on WhatsApp: https://wa.me/");
  });
});
