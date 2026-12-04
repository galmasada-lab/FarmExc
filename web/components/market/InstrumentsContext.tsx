"use client";

import { createContext, useContext } from "react";
import { useInstruments, type InstrumentsState } from "@/lib/useInstruments";

const Ctx = createContext<InstrumentsState>({ status: "loading", list: [] });

/** One poll of /api/v1/instruments shared by every market widget on the page. */
export function InstrumentsProvider({ children }: { children: React.ReactNode }) {
  const state = useInstruments();
  return <Ctx.Provider value={state}>{children}</Ctx.Provider>;
}

export function useMarket(): InstrumentsState {
  return useContext(Ctx);
}
