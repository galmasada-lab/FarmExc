import { formatBps } from "@/lib/money";

/** Change versus settlement with an arrow and words for screen readers (not colour alone). */
export function Change({ bps, className = "" }: { bps: number | null | undefined; className?: string }) {
  if (bps === null || bps === undefined) {
    return (
      <span className={className}>
        <span aria-hidden="true">—</span>
        <span className="sr-only">no change yet</span>
      </span>
    );
  }
  const arrow = bps > 0 ? "▲" : bps < 0 ? "▼" : "■";
  const words = bps > 0 ? "up" : bps < 0 ? "down" : "unchanged";
  return (
    <span className={`tabular whitespace-nowrap font-mono ${className}`}>
      <span aria-hidden="true" className="mr-0.5 text-[0.7em]">
        {arrow}
      </span>
      <span className="sr-only">{words} </span>
      {formatBps(bps)}
    </span>
  );
}
