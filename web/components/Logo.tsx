/** FarmExc wordmark: a globe (one world market) in exchange green, set in the display face. */
export function Logo({ className = "" }: { className?: string }) {
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <svg aria-hidden="true" viewBox="0 0 30 30" className="h-7 w-7 fill-none stroke-brand">
        <circle cx="15" cy="15" r="13" strokeWidth="2.5" />
        <path d="M2 15h26M15 2c5 5 5 21 0 26M15 2c-5 5-5 21 0 26" strokeWidth="2" />
      </svg>
      <span className="font-display text-xl font-bold tracking-tight">
        Farm<span className="text-brand">Exc</span>
      </span>
    </span>
  );
}
