import { describe, expect, it, vi } from "vitest";
import { CHOICES, getDataChoices, getFees, saveDataChoices } from "./data";

const ok = (data: unknown) => vi.fn(async () => new Response(JSON.stringify({ mode: "simulation", data }), { status: 200 }));

describe("data choices and fees API", () => {
  it("reads and saves both choices with the token, sending nothing else", async () => {
    const g = ok({ shareWithBuyers: false, contactByPartners: false });
    expect(await getDataChoices("T", g)).toEqual({ shareWithBuyers: false, contactByPartners: false });
    expect((g.mock.calls[0] as unknown as [string, RequestInit])[0]).toBe("/api/v1/profile/consent");
    const p = ok({ shareWithBuyers: true, contactByPartners: false, updatedMs: 5 });
    await saveDataChoices("T", { shareWithBuyers: true, contactByPartners: false, updatedMs: 1 }, p);
    const [, init] = p.mock.calls[0] as unknown as [string, RequestInit];
    expect(init.method).toBe("PUT");
    expect(init.headers).toMatchObject({ Authorization: "Bearer T" });
    expect(JSON.parse(init.body as string)).toEqual({ shareWithBuyers: true, contactByPartners: false });
  });
  it("fees refuse a non-integer amount (D3)", async () => {
    const f = ok({ takerCents: 1.5, makerCents: 50, membershipCents: 0, farmerFreeYears: 1, plan: "free" });
    await expect(getFees(f)).rejects.toThrow(/invalid amount/);
  });
  it("every choice the server knows has a label", () => {
    expect(CHOICES.map((c) => c.key)).toEqual(["shareWithBuyers", "contactByPartners"]);
  });
});
