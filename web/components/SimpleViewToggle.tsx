"use client";

import { useEffect, useState } from "react";
import { readSimple, setSimple } from "@/lib/simple";

/** Switch between the simple farmer view and the full site with the exchange. */
export function SimpleViewToggle({
  defaultOn = false,
}: {
  defaultOn?: boolean;
}) {
  const [on, setOn] = useState<boolean | null>(null);
  useEffect(() => {
    const stored = readSimple();
    const v = stored ?? defaultOn;
    if (stored === null && defaultOn) setSimple(true);
    setOn(v);
  }, [defaultOn]);
  if (on === null) return null;
  return (
    <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
      <input
        type="checkbox"
        checked={on}
        onChange={(e) => {
          setSimple(e.target.checked);
          setOn(e.target.checked);
        }}
      />
      Simple view (hide the exchange)
    </label>
  );
}
