"use client";

import { useEffect } from "react";

/** Registers the offline worker (public/sw.js) so the site installs as an app on phones. */
export function RegisterSW() {
  useEffect(() => {
    if (
      !("serviceWorker" in navigator) ||
      process.env.NODE_ENV !== "production"
    )
      return;
    navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch(() => {
      /* not supported or blocked: the site works the same without it */
    });
  }, []);
  return null;
}
