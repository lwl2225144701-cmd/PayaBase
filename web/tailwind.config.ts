import type { Config } from "tailwindcss";

export default {
  darkMode: ["selector", '[data-theme="dark"]'],
  content: ["./index.html", "./src/**/*.{ts,tsx}", "../eval/web/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        canvas: "rgb(var(--bg-canvas) / <alpha-value>)",
        surface: "rgb(var(--bg-surface) / <alpha-value>)",
        elevated: "rgb(var(--bg-elevated) / <alpha-value>)",
        subtle: "rgb(var(--bg-subtle) / <alpha-value>)",
        ink: {
          DEFAULT: "rgb(var(--text-primary) / <alpha-value>)",
          secondary: "rgb(var(--text-secondary) / <alpha-value>)",
          muted: "rgb(var(--text-muted) / <alpha-value>)",
        },
        line: {
          DEFAULT: "rgb(var(--border-subtle) / <alpha-value>)",
          strong: "rgb(var(--border-strong) / <alpha-value>)",
        },
        accent: {
          DEFAULT: "rgb(var(--accent) / <alpha-value>)",
          hover: "rgb(var(--accent-hover) / <alpha-value>)",
          fg: "rgb(var(--accent-fg) / <alpha-value>)",
          soft: "rgb(var(--accent-soft) / <alpha-value>)",
          border: "rgb(var(--accent-border) / <alpha-value>)",
        },
        conflict: {
          DEFAULT: "rgb(var(--status-conflict) / <alpha-value>)",
          soft: "rgb(var(--status-conflict-soft) / <alpha-value>)",
          border: "rgb(var(--status-conflict-border) / <alpha-value>)",
        },
        aligned: {
          DEFAULT: "rgb(var(--status-aligned) / <alpha-value>)",
          soft: "rgb(var(--status-aligned-soft) / <alpha-value>)",
          border: "rgb(var(--status-aligned-border) / <alpha-value>)",
        },
        gap: {
          DEFAULT: "rgb(var(--status-gap) / <alpha-value>)",
          soft: "rgb(var(--status-gap-soft) / <alpha-value>)",
          border: "rgb(var(--status-gap-border) / <alpha-value>)",
        },
        ok: {
          DEFAULT: "rgb(var(--status-aligned) / <alpha-value>)",
          soft: "rgb(var(--status-aligned-soft) / <alpha-value>)",
          border: "rgb(var(--status-aligned-border) / <alpha-value>)",
        },
        warn: {
          DEFAULT: "rgb(var(--status-warn) / <alpha-value>)",
          soft: "rgb(var(--status-warn-soft) / <alpha-value>)",
          border: "rgb(var(--status-warn-border) / <alpha-value>)",
        },
        danger: {
          DEFAULT: "rgb(var(--status-conflict) / <alpha-value>)",
          soft: "rgb(var(--status-conflict-soft) / <alpha-value>)",
          border: "rgb(var(--status-conflict-border) / <alpha-value>)",
        },
      },
      boxShadow: {
        panel: "var(--shadow-panel)",
        card: "var(--shadow-card)",
        float: "var(--shadow-float)",
        popover: "var(--shadow-popover)",
      },
      borderRadius: {
        xl: "0.875rem",
        "2xl": "1.125rem",
      },
    },
  },
  plugins: [],
} satisfies Config;
