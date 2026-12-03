/** FarmExc wordmark: a grain head drawn as rising bars (market + crop). */
export function Logo({ className = "" }: { className?: string }) {
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <svg aria-hidden="true" viewBox="0 0 32 32" className="h-7 w-7">
        <rect width="32" height="32" rx="8" className="fill-brand" />
        <path d="M16 26V9" className="stroke-brand-fg" strokeWidth="2.2" strokeLinecap="round" />
        <path
          d="M16 13c-3-.5-5-2.6-5.5-5.5 3 .4 5 2.4 5.5 5.5Zm0 0c3-.5 5-2.6 5.5-5.5-3 .4-5 2.4-5.5 5.5Zm0 6c-3-.5-5-2.6-5.5-5.5 3 .4 5 2.4 5.5 5.5Zm0 0c3-.5 5-2.6 5.5-5.5-3 .4-5 2.4-5.5 5.5Z"
          className="fill-brand-fg"
        />
      </svg>
      <span className="text-lg font-bold tracking-tight">
        Farm<span className="text-brand">Exc</span>
      </span>
    </span>
  );
}
