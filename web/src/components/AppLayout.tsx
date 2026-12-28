import { useState, type ReactNode } from "react";
import { NavLink } from "react-router-dom";
import { Database, Menu, MessageSquare, SlidersHorizontal, Sparkles, X } from "lucide-react";

const NAV_ITEMS = [
  { to: "/chat", label: "对话", icon: MessageSquare },
  { to: "/kb", label: "知识库", icon: Database },
  { to: "/settings", label: "模型设置", icon: SlidersHorizontal },
];

export function AppLayout({ children }: { children: ReactNode }) {
  const [mobileOpen, setMobileOpen] = useState(false);

  const sidebarContent = (
    <div className="flex h-full flex-col">
      <div className="flex items-center justify-between border-b border-slate-200/80 px-4 py-4">
        <div className="flex items-center gap-2.5">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-[linear-gradient(135deg,#2563eb,#9333ea)] text-white shadow-sm">
            <Sparkles className="h-4 w-4" />
          </div>
          <div className="leading-tight">
            <div className="text-[15px] font-semibold tracking-tight text-slate-900">PayaBase</div>
            <div className="text-[11px] text-slate-500">轻量 AI 知识库 · Go</div>
          </div>
        </div>
        <button
          type="button"
          onClick={() => setMobileOpen(false)}
          className="rounded-md p-1 text-slate-400 hover:bg-slate-100 md:hidden"
          aria-label="关闭菜单"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <nav className="flex-1 space-y-1 p-2.5">
        {NAV_ITEMS.map(({ to, label, icon: Icon }) => (
          <NavLink
            key={to}
            to={to}
            onClick={() => setMobileOpen(false)}
            className={({ isActive }) =>
              [
                "flex items-center gap-2.5 rounded-lg px-3 py-2.5 text-sm font-medium transition",
                isActive
                  ? "bg-indigo-50 text-indigo-700 shadow-xs"
                  : "text-slate-600 hover:bg-slate-100/80 hover:text-slate-900",
              ].join(" ")
            }
          >
            {({ isActive }) => (
              <>
                <Icon className={["h-4 w-4", isActive ? "text-indigo-600" : "text-slate-400"].join(" ")} />
                <span>{label}</span>
              </>
            )}
          </NavLink>
        ))}
      </nav>

      <div className="border-t border-slate-200/70 px-4 py-3 text-[11px] text-slate-400">
        SQLite FTS5 · 无向量 Agentic 检索
      </div>
    </div>
  );

  return (
    <div className="h-screen overflow-hidden bg-[radial-gradient(1200px_circle_at_0%_0%,rgba(99,102,241,0.14),transparent_55%),radial-gradient(900px_circle_at_100%_0%,rgba(147,51,234,0.12),transparent_55%),linear-gradient(to_bottom,#f8fafc,#f5f7ff)]">
      {/* Mobile Header */}
      <div className="flex h-12 items-center justify-between border-b border-slate-200/80 bg-white/80 px-4 backdrop-blur md:hidden">
        <button
          type="button"
          onClick={() => setMobileOpen(true)}
          className="rounded-md p-1.5 text-slate-600 hover:bg-slate-100"
          aria-label="打开导航"
        >
          <Menu className="h-5 w-5" />
        </button>
        <span className="text-sm font-semibold text-slate-900">PayaBase</span>
        <div className="w-8" />
      </div>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex md:hidden">
          <div className="fixed inset-0 bg-slate-900/30 backdrop-blur-xs" onClick={() => setMobileOpen(false)} />
          <aside className="relative z-10 w-60 bg-white shadow-xl">{sidebarContent}</aside>
        </div>
      )}

      <div className="mx-auto flex h-[calc(100vh-3rem)] max-w-[1520px] gap-4 p-3 md:h-screen md:p-5">
        <aside className="hidden w-52 shrink-0 flex-col overflow-hidden rounded-xl border border-slate-200/80 bg-white/80 shadow-sm backdrop-blur md:flex">
          {sidebarContent}
        </aside>
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-slate-200/80 bg-white/85 shadow-sm backdrop-blur">
          {children}
        </main>
      </div>
    </div>
  );
}
