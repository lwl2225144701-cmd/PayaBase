import { useState, type ReactNode } from "react";
import { NavLink } from "react-router-dom";
import {
  BookMarked,
  Library,
  Menu,
  MessageSquareText,
  Palette,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { THEMES, useTheme } from "@/lib/theme";

const NAV_ITEMS = [
  { to: "/chat", label: "对话问答", desc: "原文溯源对话", icon: MessageSquareText },
  { to: "/kb", label: "知识藏书", desc: "文档与全文检索", icon: Library },
  { to: "/settings", label: "模型设置", desc: "API 与本地模型", icon: SlidersHorizontal },
];

export function AppLayout({ children }: { children: ReactNode }) {
  const [mobileOpen, setMobileOpen] = useState(false);
  const { theme, setTheme } = useTheme();

  const sidebarContent = (
    <div className="flex h-full flex-col bg-surface text-ink">
      {/* Brand Header */}
      <div className="flex items-center justify-between border-b border-line px-4 py-4">
        <div className="flex items-center gap-3">
          <div className="brand-badge flex h-9 w-9 items-center justify-center rounded-xl text-accent-fg shadow-card">
            <BookMarked className="h-4 w-4" />
          </div>
          <div className="leading-tight">
            <div className="text-[15px] font-bold tracking-tight text-ink">PayaBase</div>
            <div className="mt-0.5 text-[11px] text-ink-muted">个人 AI 知识书房</div>
          </div>
        </div>
        <button
          type="button"
          onClick={() => setMobileOpen(false)}
          className="rounded-lg p-1 text-ink-muted hover:bg-subtle hover:text-ink md:hidden"
          aria-label="关闭菜单"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Main Nav */}
      <nav className="flex-1 space-y-1.5 px-3 py-3.5">
        <div className="px-2 pb-1 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
          工作区
        </div>
        {NAV_ITEMS.map(({ to, label, icon: Icon }) => (
          <NavLink
            key={to}
            to={to}
            onClick={() => setMobileOpen(false)}
            className={({ isActive }) =>
              [
                "group relative flex items-center gap-3 rounded-xl px-3 py-2.5 text-sm font-medium transition-all",
                isActive
                  ? "bg-accent-soft text-accent shadow-2xs ring-1 ring-accent-border/70"
                  : "text-ink-secondary hover:bg-subtle/80 hover:text-ink",
              ].join(" ")
            }
          >
            {({ isActive }) => (
              <>
                {isActive && (
                  <span className="absolute left-0 top-2 bottom-2 w-1 rounded-r-full bg-accent" />
                )}
                <Icon
                  className={[
                    "h-4 w-4 shrink-0 transition",
                    isActive ? "text-accent" : "text-ink-muted group-hover:text-ink",
                  ].join(" ")}
                />
                <span className="truncate">{label}</span>
              </>
            )}
          </NavLink>
        ))}
      </nav>

      {/* Theme Switcher Card */}
      <div className="border-t border-line p-3">
        <div className="mb-2 flex items-center gap-1.5 px-1 text-[11px] font-medium text-ink-muted">
          <Palette className="h-3.5 w-3.5" />
          <span>外观主题</span>
        </div>
        <div className="grid grid-cols-2 gap-1.5">
          {THEMES.map((t) => {
            const active = theme === t.id;
            return (
              <button
                key={t.id}
                type="button"
                onClick={() => setTheme(t.id)}
                title={t.subtitle}
                className={[
                  "flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-xs transition",
                  active
                    ? "border-accent bg-accent-soft/80 font-semibold text-accent"
                    : "border-line bg-elevated/70 text-ink-secondary hover:border-line-strong hover:text-ink",
                ].join(" ")}
              >
                <span
                  className="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border border-black/10"
                  style={{ backgroundColor: t.swatchBg }}
                >
                  <span
                    className="h-1.5 w-1.5 rounded-full"
                    style={{ backgroundColor: t.swatchAccent }}
                  />
                </span>
                <span className="truncate">{t.name}</span>
              </button>
            );
          })}
        </div>
        <div className="mt-2.5 px-1 text-[10px] text-ink-muted/80">
          SQLite FTS5 · Agentic 原文检索
        </div>
      </div>
    </div>
  );

  return (
    <div className="h-screen overflow-hidden">
      {/* Mobile Header */}
      <div className="flex h-12 items-center justify-between border-b border-line bg-surface/90 px-4 backdrop-blur md:hidden">
        <button
          type="button"
          onClick={() => setMobileOpen(true)}
          className="rounded-lg p-1.5 text-ink-secondary hover:bg-subtle"
          aria-label="打开导航"
        >
          <Menu className="h-5 w-5" />
        </button>
        <div className="flex items-center gap-2">
          <span className="brand-badge flex h-6 w-6 items-center justify-center rounded-md text-accent-fg">
            <BookMarked className="h-3.5 w-3.5" />
          </span>
          <span className="text-sm font-bold text-ink">PayaBase</span>
        </div>
        <div className="w-8" />
      </div>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex md:hidden">
          <div
            className="fixed inset-0 bg-black/40 backdrop-blur-xs"
            onClick={() => setMobileOpen(false)}
          />
          <aside className="relative z-10 w-60 shadow-float">{sidebarContent}</aside>
        </div>
      )}

      <div className="mx-auto flex h-[calc(100vh-3rem)] max-w-[1560px] gap-3.5 p-2.5 md:h-screen md:gap-4 md:p-4">
        <aside className="hidden w-56 shrink-0 flex-col overflow-hidden rounded-2xl border border-line bg-surface shadow-panel md:flex">
          {sidebarContent}
        </aside>
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-2xl border border-line bg-surface shadow-panel">
          {children}
        </main>
      </div>
    </div>
  );
}
