import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import { climb, leafHash, sha256Hex, verify, type Proof } from "./proof";

const h = (b: Buffer | string) => createHash("sha256").update(b).digest("hex");
const node = (l: string, r: string) => h(Buffer.concat([Buffer.from([1]), Buffer.from(l, "hex"), Buffer.from(r, "hex")]));
const MAGIC = Buffer.from("004f70656e54696d657374616d7073000050726f6f6600bf89e2e884e89294", "hex");

describe("proof", () => {
  it("hashes a leaf exactly like the server (anchor_test.go leafVector)", async () => {
    expect(await leafHash({ kind: "passport", ref: "shp-1", digest: h("x") })).toBe("eec7f51f9c4b8ba155587884ff7ad45665918d4d9e2e7107683f8585338b8a79");
    expect(await sha256Hex("x")).toBe(h("x"));
  });

  it("climbs a three-leaf tree and catches a changed body, path or file", async () => {
    const body = '{"v":1,"shipmentId":"shp-2"}';
    const leaves = [
      { kind: "escrow" as const, ref: "esc-1", digest: h("e") },
      { kind: "passport" as const, ref: "shp-2", digest: h(body) },
      { kind: "passport" as const, ref: "shp-3", digest: h("p3") },
    ];
    const lh = await Promise.all(leaves.map(leafHash));
    const root = node(node(lh[0]!, lh[1]!), lh[2]!); // odd leaf carried up
    expect(await climb(lh[2]!, [{ side: "L", hash: node(lh[0]!, lh[1]!) }])).toBe(root);
    const ots = Buffer.concat([MAGIC, Buffer.from([1, 8]), Buffer.from(root, "hex"), Buffer.from([0])]).toString("base64");
    const proof: Proof = {
      leaf: leaves[1]!,
      leafHash: lh[1]!,
      path: [
        { side: "L", hash: lh[0]! },
        { side: "R", hash: lh[2]! },
      ],
      batch: { id: 1, root, leaves: 3, calendars: [], status: "pending", createdMs: 0 },
      ots,
    };
    expect(await verify(proof, body)).toEqual({ leaf: true, root: true, ots: true, body: true });
    expect((await verify(proof, body + " ")).body).toBe(false);
    expect((await verify({ ...proof, path: [proof.path[1]!, proof.path[0]!] })).root).toBe(false);
    expect((await verify({ ...proof, batch: { ...proof.batch, root: h("other") } })).ots).toBe(false);
    expect((await verify({ ...proof, path: [{ side: "L", hash: "zz" }] })).root).toBe(false);
  });
});
