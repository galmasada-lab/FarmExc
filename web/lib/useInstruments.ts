"use client";

import { useEffect, useState } from "react";
import { getInstruments, type Instrument } from "./api";

export type InstrumentsState =
  | { status: "loading"; list: Instrument[] }
  | { status: "ready"; list: Instrument[]; updated: number }
  | { status: "error"; list: Instrument[]; message: string };

/** Refresh interval for the public pages; the terminal uses the WebSocket stream instead. */
export const POLL_MS = 15_000;

/**
 * The listed contracts, refreshed every POLL_MS while the page is visible. After a failure the
 * last good list stays on screen with an error state, so a blip does not blank the page.
 */
export function useInstruments(): InstrumentsState {
  const [state, setState] = useState<InstrumentsState>({
    status: "loading",
    list: [],
  });

  useEffect(() => {
    let ctl: AbortController | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stopped = false;

    const load = async () => {
      if (stopped) return;
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        timer = setTimeout(load, POLL_MS);
        return;
      }
      ctl = new AbortController();
      try {
        const list = await getInstruments(ctl.signal);
        if (!stopped) setState({ status: "ready", list, updated: Date.now() });
      } catch (e) {
        if (stopped || (e instanceof DOMException && e.name === "AbortError")) return;
        const message = e instanceof Error ? e.message : "Market data is unavailable.";
        setState((prev) => ({ status: "error", list: prev.list, message }));
      }
      if (!stopped) timer = setTimeout(load, POLL_MS);
    };
    void load();
    return () => {
      stopped = true;
      ctl?.abort();
      clearTimeout(timer);
    };
  }, []);

  return state;
}
