export function BrandLogo({ className = "h-6 w-6" }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 32 32"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      aria-hidden="true"
    >
      <path
        d="M16 2.5L27.7 9.25V22.75L16 29.5L4.3 22.75V9.25L16 2.5Z"
        fill="#4D6BFE"
      />
      <path
        d="M16 2.5L27.7 9.25L16 16L4.3 9.25L16 2.5Z"
        fill="#728BFF"
      />
      <path
        d="M16 16L27.7 9.25V22.75L16 29.5V16Z"
        fill="#3956E8"
      />
      <path
        d="M16 7.4L22.8 11.35L16 15.3L9.2 11.35L16 7.4Z"
        fill="#FFFFFF"
        fillOpacity="0.92"
      />
      <path
        d="M16 16.4V25.2"
        stroke="#FFFFFF"
        strokeWidth="2"
        strokeLinecap="round"
        strokeOpacity="0.88"
      />
    </svg>
  );
}
