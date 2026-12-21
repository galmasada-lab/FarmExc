import { describe, expect, it } from "vitest";
import { documentProblems, sha256Hex, trackRecord, type SupplierProfile } from "./buyerTrust";

describe("documentProblems", () => {
  const ok = { type: "phytosanitary_certificate", issuer: "Plant Quarantine Wing", number: "PQ-2026/42", issuedOn: "2026-12-20", sha256: "a".repeat(64) };
  const today = new Date("2026-12-21T09:00:00Z");
  it("accepts a complete document", () => {
    expect(documentProblems(ok, today)).toEqual({});
  });
  it("flags each bad field", () => {
    expect(Object.keys(documentProblems({ type: "", issuer: "<b>", number: "", issuedOn: "2026-02-30", sha256: "" }, today)).sort()).toEqual(
      ["issuedOn", "issuer", "number", "sha256", "type"],
    );
    expect(documentProblems({ ...ok, issuedOn: "2027-01-10" }, today).issuedOn).toMatch(/future/);
  });
});

describe("sha256Hex", () => {
  it("fingerprints like sha256sum", async () => {
    expect(await sha256Hex(new TextEncoder().encode("abc").buffer as ArrayBuffer)).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
  });
});

describe("trackRecord", () => {
  const base: SupplierProfile = {
    account: "coop1",
    name: "",
    accountType: "cooperative",
    country: "BD",
    verified: true,
    deals: { total: 3, completed: 2, open: 1, refunded: 0, cancelled: 0, disputed: 1 },
    rescue: { sales: 1, released: 1, disputed: 0 },
    documents: { submitted: 5, accepted: 4, rejected: 1, firstTimePct: 75 },
    certificates: [],
    simulated: true,
  };
  it("sums deals and rescue sales", () => {
    expect(trackRecord(base)).toBe("3 deals completed · 1 disputed · documents right first time 75%");
  });
  it("is plain for a new supplier", () => {
    expect(
      trackRecord({ ...base, deals: { ...base.deals, completed: 0, disputed: 0 }, rescue: { sales: 0, released: 0, disputed: 0 }, documents: { ...base.documents, firstTimePct: -1 } }),
    ).toBe("0 deals completed");
  });
});
