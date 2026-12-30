export function BrandLogo({ className = "h-6 w-6" }: { className?: string }) {
  return (
    <span
      className={`sapphire-enamel inline-flex shrink-0 items-center justify-center rounded-[7px] ${className}`}
      aria-hidden="true"
    >
      <svg
        className="h-[54%] w-[54%]"
        viewBox="0 0 24 24"
        fill="none"
        stroke="white"
        strokeWidth="2.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 2L3.5 7v10L12 22l8.5-5V7L12 2z" />
        <path d="M12 22V12" />
        <path d="M20.5 7L12 12 3.5 7" />
      </svg>
    </span>
  );
}
