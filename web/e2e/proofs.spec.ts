import { createHash } from "node:crypto";
import { expect, test, type Page, type Route } from "@playwright/test";
import { axeViolations, layoutProblems, open, WIDTHS } from "./checks";
import { mockApi } from "./fixtures";

// Public proofs (server/internal/anchor) and the shipment passport (rescue/passport.go): the pages
// re-check each proof in the browser. The answers below are built like the server builds them.

const h = (b: Buffer | string) => createHash("sha256").update(b).digest("hex");
const leafHash = (kind: string, ref: string, digest: string) => h(Buffer.concat([Buffer.from([0]), Buffer.from(`${kind}|${ref}|${digest}`)]));
const node = (l: string, r: string) => h(Buffer.concat([Buffer.from([1]), Buffer.from(l, "hex"), Buffer.from(r, "hex")]));
const MAGIC = Buffer.from("004f70656e54696d657374616d7073000050726f6f6600bf89e2e884e89294", "hex");
const CODE = "abcdefghijklmnopqrstuvwxyz";

const passport = {
  v: 1,
  shipmentId: "shp-1",
  simulated: true,
  product: "potato",
  variety: "Diamant",
  grade: "A",
  kg: 20000,
  origin: { place: "Bogura cold store", country: "BD", farmId: "BD-BOG-0042", plotSha256: h("plot"), plotPoints: 3, coopMember: true, harvestedOn: "2026-03-15", storage: "cold" },
  journey: { carrier: "simulated carrier", route: "truck+ocean+truck", mode: "ocean", reefer: false, days: 15, state: "inspected", tempBreaches: 0 },
  timeline: [
    { state: "booked", ts: "2026-12-01T06:00:00Z" },
    { state: "goods_in_transit", ts: "2026-12-02T06:00:00Z" },
    { state: "arrived", ts: "2026-12-16T06:00:00Z" },
    { state: "inspected", ts: "2026-12-16T09:00:00Z", note: "inspection passed" },
  ],
  customs: [
    { ts: "2026-12-02T05:00:00Z", country: "BD", direction: "export", ref: "C-2026/118", status: "cleared" },
    { ts: "2026-12-16T05:00:00Z", country: "MY", direction: "import", ref: "K1-778", status: "cleared" },
  ],
  spec: { grade: "A", maxDefectBps: 500 },
  inspection: { grade: "A", defectBps: 150, passed: true, reportSha256: h("report"), tsMs: 1797411600000 },
  payment: "released",
};
const body = JSON.stringify(passport);
const digest = h(body);

function proofFor(kind: string, ref: string, d: string, status: "pending" | "confirmed" = "confirmed") {
  const lh = leafHash(kind, ref, d);
  const other = leafHash("escrow", "esc-9", h("e9"));
  const root = node(lh, other);
  const ots = Buffer.concat([MAGIC, Buffer.from([1, 8]), Buffer.from(root, "hex"), Buffer.from([0])]).toString("base64");
  return {
    leaf: { kind, ref, digest: d },
    leafHash: lh,
    path: [{ side: "R", hash: other }],
    batch: { id: 7, root, leaves: 2, calendars: ["https://a.pool.opentimestamps.org"], status, bitcoinHeight: status === "confirmed" ? 927001 : 0, createdMs: 1797411600000, confirmedMs: 1797422400000 },
    ots,
  };
}

const ok = (route: Route, status: number, data: unknown) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", error }) });

async function mockProofs(page: Page, opts: { tampered?: boolean; current?: boolean } = {}) {
  await mockApi(page);
  await page.route("**/api/v1/passports/**", (route) => {
    const code = new URL(route.request().url()).pathname.split("/").pop();
    if (code !== CODE) return err(route, 404, "not found");
    const shown = opts.tampered ? body.replace('"kg":20000', '"kg":25000') : body;
    return ok(route, 200, { code, passport: JSON.parse(shown), body: shown, digest: h(shown), proof: proofFor("passport", "shp-1", digest), current: opts.current ?? !opts.tampered });
  });
  await page.route("**/api/v1/proofs/**", (route) => {
    const [, , , , kind, ref] = new URL(route.request().url()).pathname.split("/");
    if (kind === "escrow" && ref === "esc-1") return ok(route, 200, proofFor("escrow", "esc-1", h("head"), "pending"));
    return err(route, 404, "not anchored yet: records are anchored about once an hour");
  });
  await page.route("**/api/v1/anchor/status", (route) =>
    ok(route, 200, {
      enabled: true,
      method: "OpenTimestamps (Bitcoin)",
      calendars: ["https://a.pool.opentimestamps.org", "https://b.pool.opentimestamps.org"],
      batches: [proofFor("escrow", "esc-1", h("head"), "pending").batch, { ...proofFor("passport", "shp-1", digest).batch, id: 6 }],
      anchored: 3,
      confirmedBatches: 1,
      pendingBatches: 1,
    }),
  );
}

for (const width of WIDTHS) {
  test(`shipment passport with QR and a proof that checks out, ${width}px`, async ({ page }) => {
    await mockProofs(page);
    await open(page, `/passport/?code=${CODE}`, width);
    const pp = page.getByTestId("passport");
    await expect(pp).toContainText("20 t of potato");
    await expect(pp.getByTestId("qr")).toBeVisible();
    await expect(pp.getByTestId("passport-customs")).toContainText("Export from Bangladesh: cleared");
    await expect(pp.getByTestId("passport-inspection")).toContainText("passed");
    await expect(pp.getByTestId("passport-timeline").locator("li")).toHaveCount(4);
    await expect(pp.getByTestId("proof-verdict")).toHaveText("The checks run in your browser passed.");
    await expect(pp.getByTestId("proof-bitcoin")).toContainText("block 927001");
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });
}

test("a changed passport fails the check; an unknown code says so", async ({ page }) => {
  await mockProofs(page, { tampered: true, current: true });
  await open(page, `/passport/?code=${CODE}`, 1280);
  await expect(page.getByTestId("proof-verdict")).toHaveText("This proof does not check out.");
  await page.goto(`/passport/?code=${"z".repeat(26)}`);
  await expect(page.getByTestId("passport-error")).toHaveText("No shipment has this passport code.");
  await page.goto("/passport/?code=nope");
  await expect(page.getByTestId("passport-error")).toContainText("no valid passport code");
});

test("verify page: escrow proof, a record not anchored yet, and the latest runs", async ({ page }) => {
  await mockProofs(page);
  await open(page, "/verify/", 1280);
  await expect(page.getByTestId("anchor-batch")).toHaveCount(2);
  await page.getByTestId("verify-ref").fill("esc-1");
  await page.getByTestId("verify-submit").click();
  await expect(page.getByTestId("proof-verdict")).toHaveText("The checks run in your browser passed.");
  await expect(page.getByTestId("proof-bitcoin")).toContainText("Waiting for a Bitcoin block");
  const [dl] = await Promise.all([page.waitForEvent("download"), page.getByText("Check it without FarmExc").click().then(() => page.getByTestId("proof-ots").click())]);
  expect(dl.suggestedFilename()).toBe("farmexc-anchor-7.ots");
  await page.getByTestId("verify-kind").selectOption("passport");
  await page.getByTestId("verify-ref").fill("shp-404");
  await page.getByTestId("verify-submit").click();
  await expect(page.getByTestId("verify-error")).toContainText("not anchored yet");
  expect(await axeViolations(page)).toEqual([]);
});

test("a shipment party opens the passport from the shipment list", async ({ page }) => {
  await mockApi(page, { signedIn: "buyer-b" });
  await page.route("**/api/v1/rescue/shipments/*/passport", (route) => ok(route, 200, { code: CODE, passport, body, digest }));
  await open(page, "/rescue/", 1280);
  const first = page.getByTestId("shipment").first();
  await first.getByTestId("passport-issue").click();
  await expect(first.getByTestId("passport-link")).toHaveAttribute("href", `/passport/?code=${CODE}`);
});
