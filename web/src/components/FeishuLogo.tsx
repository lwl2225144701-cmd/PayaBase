import { useId } from "react";

interface FeishuLogoProps {
  className?: string;
}

/**
 * Official-style teal & sapphire dual-wing Feishu SVG icon matching the finalized prototype.
 */
export function FeishuLogo({ className = "h-4 w-4" }: FeishuLogoProps) {
  const uid = useId().replace(/:/g, "");
  const topId = `fs-top-${uid}`;
  const botId = `fs-bot-${uid}`;
  return (
    <svg viewBox="0 0 32 32" className={className} aria-hidden="true">
      <defs>
        <linearGradient id={topId} x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stopColor="#00D6B9" />
          <stop offset="100%" stopColor="#14B8A6" />
        </linearGradient>
        <linearGradient id={botId} x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stopColor="#3370FF" />
          <stop offset="100%" stopColor="#1D4ED8" />
        </linearGradient>
      </defs>
      <path
        d="M5.5 6.5L19.8 11.2C21.1 11.6 21.8 13.0 21.2 14.3L17.6 21.8C15.5 17.8 11.4 13.6 5.5 11.0V6.5Z"
        fill={`url(#${topId})`}
      />
      <path
        d="M5.5 11.0C11.4 13.6 15.5 17.8 17.6 21.8L26.5 17.2C24.4 23.0 19.2 26.5 13.4 26.5C9.4 26.5 6.6 24.4 5.5 21.6V11.0Z"
        fill={`url(#${botId})`}
      />
      <path
        d="M12.6 16.0L21.2 14.3L17.6 21.8C16.2 19.4 14.5 17.4 12.6 16.0Z"
        fill="#0F4C81"
        fillOpacity="0.28"
      />
    </svg>
  );
}
