import { describe, expect, it, vi } from "vitest";
import { ApiError, call, getAccount, getInstruments, openSession } from "./api";

function reply(status: number, body: unknown): typeof fetch {
  return vi.fn(
    async () =>
      new Response(typeof body === "string" ? body : JSON.stringify(body), {
        status,
      }),
  ) as unknown as typeof fetch;
}

describe("call", () => {
  it("unwraps simulation data", async () => {
    const f = reply(200, {
      mode: "simulation",
      data: [{ symbol: "FX-WHT-SPOT", lastCents: 23025 }],
    });
    await expect(getInstruments(undefined, f)).resolves.toEqual([{ symbol: "FX-WHT-SPOT", lastCents: 23025 }]);
  });

  it("treats a null list as empty", async () => {
    await expect(getInstruments(undefined, reply(200, { mode: "simulation", data: null }))).resolves.toEqual([]);
  });

  it("refuses replies not marked as simulation, even successful ones", async () => {
    for (const mode of [undefined, "live", "SIMULATION"]) {
      const err = await getInstruments(undefined, reply(200, { mode, data: [] })).catch((e) => e);
      expect(err).toBeInstanceOf(ApiError);
      expect(err.message).toMatch(/not mark its reply as simulated/);
    }
  });

  it("refuses non-integer amounts anywhere in the data", async () => {
    const bad = [
      { mode: "simulation", data: [{ symbol: "X", lastCents: 1.5 }] },
      { mode: "simulation", data: { positions: [{ markCents: "100" }] } },
      { mode: "simulation", data: { cashCents: 2 ** 60 } },
    ];
    for (const b of bad) {
      await expect(call("/x", {}, reply(200, b))).rejects.toThrow(/invalid amount/);
    }
  });

  it("passes the server's error message and status", async () => {
    const err = await openSession(
      "x",
      "pw-1234567890",
      true,
      reply(400, {
        mode: "simulation",
        error: "account must be 3-32 characters",
      }),
    ).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err.status).toBe(400);
    expect(err.message).toBe("account must be 3-32 characters");
  });

  it("reports an unreachable server as status 0", async () => {
    const f = vi.fn(async () => {
      throw new TypeError("fetch failed");
    }) as unknown as typeof fetch;
    const err = await getInstruments(undefined, f).catch((e) => e);
    expect(err.status).toBe(0);
  });

  it("reports a non-JSON reply (e.g. a proxy error page)", async () => {
    const err = await getInstruments(undefined, reply(502, "<html>Bad gateway</html>")).catch((e) => e);
    expect(err.status).toBe(502);
  });

  it("sends JSON bodies and bearer tokens", async () => {
    const f = vi.fn(
      async () => new Response(JSON.stringify({ mode: "simulation", data: {} })),
    ) as unknown as typeof fetch;
    await openSession("green-farm", "spring-wheat-26", true, f);
    await openSession("green-farm", "spring-wheat-26", false, f);
    await getAccount("tok123", undefined, f);
    const calls = (f as unknown as { mock: { calls: [string, RequestInit][] } }).mock.calls;
    expect(calls[0]![0]).toBe("/api/v1/session");
    expect(calls[0]![1].method).toBe("POST");
    expect(calls[0]![1].body).toBe('{"account":"green-farm","password":"spring-wheat-26","create":true}');
    expect(calls[1]![1].body).toBe('{"account":"green-farm","password":"spring-wheat-26"}');
    expect((calls[0]![1].headers as Record<string, string>)["Content-Type"]).toBe("application/json");
    expect(calls[2]![0]).toBe("/api/v1/account");
    expect((calls[2]![1].headers as Record<string, string>)["Authorization"]).toBe("Bearer tok123");
  });
});
