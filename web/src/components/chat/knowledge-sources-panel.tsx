"use client";

import { useEffect, useRef, type RefObject } from "react";
import { useRouter } from "next/navigation";
import { BookOpen, Cloud, FileText, HardDrive, NotebookPen, Sparkles } from "lucide-react";

interface KnowledgeSourcesPanelProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** 触发本地文件选择(对接 attachment-upload 的 fileInputRef) */
  onPickLocalFile: () => void;
  /** 触发飞书文档弹窗 */
  onOpenFeishu: () => void;
  /** 触发 Google Drive 弹窗 */
  onOpenDrive: () => void;
  /** 是否有可用知识库(决定"个人知识库"是否可点) */
  hasKnowledgeBase: boolean;
  disabled?: boolean;
}

/**
 * 输入区下方右侧的"知识来源与工具"浮层（占位）。
 * 点击各源项目触发对应动作;真实接入时把 onPickLocalFile/onOpenFeishu/onOpenDrive 接 chat-page 已有的 ref/state。
 */
export function KnowledgeSourcesPanel({
  open,
  onOpenChange,
  onPickLocalFile,
  onOpenFeishu,
  onOpenDrive,
  hasKnowledgeBase,
  disabled,
}: KnowledgeSourcesPanelProps) {
  const router = useRouter();
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onClick = (e: MouseEvent) => {
      if (!panelRef.current) return;
      if (!panelRef.current.contains(e.target as Node)) onOpenChange(false);
    };
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === "Escape") onOpenChange(false);
    };
    document.addEventListener("mousedown", onClick);
    document.addEventListener("keydown", onEsc);
    return () => {
      document.removeEventListener("mousedown", onClick);
      document.removeEventListener("keydown", onEsc);
    };
  }, [open, onOpenChange]);

  const handleAction = (action: () => void) => {
    onOpenChange(false);
    action();
  };

  const items: Array<{
    key: string;
    icon: typeof FileText;
    label: string;
    onClick?: () => void;
    disabled?: boolean;
    badge?: string;
  }> = [
    {
      key: "local",
      icon: FileText,
      label: "本地文件",
      onClick: disabled ? undefined : () => handleAction(onPickLocalFile),
    },
    {
      key: "feishu",
      icon: Cloud,
      label: "飞书文档",
      onClick: disabled ? undefined : () => handleAction(onOpenFeishu),
    },
    {
      key: "drive",
      icon: HardDrive,
      label: "Drive 文档",
      onClick: disabled ? undefined : () => handleAction(onOpenDrive),
    },
    {
      key: "kb",
      icon: BookOpen,
      label: "个人知识库",
      onClick:
        disabled || !hasKnowledgeBase ? undefined : () => handleAction(() => router.push("/kb")),
    },
    {
      key: "note",
      icon: NotebookPen,
      label: "笔记",
      disabled: true,
      badge: "敬请期待",
    },
  ];

  return (
    <>
      <button
        type="button"
        disabled={disabled}
        onClick={() => onOpenChange(!open)}
        className="inline-flex items-center gap-1 rounded-md border border-border/70 bg-background/70 px-2 py-1 text-xs shadow-sm transition-colors hover:bg-background disabled:opacity-50"
        title="知识来源与工具"
      >
        <Sparkles className="h-3 w-3 opacity-70" />
        <span>来源</span>
      </button>

      {open && (
        <div
          ref={panelRef}
          className="absolute bottom-full right-0 z-40 mb-2 w-[240px] rounded-lg border border-border/70 bg-background/95 p-2 shadow-xl backdrop-blur"
        >
          <div className="mb-1 px-2 text-[10px] uppercase tracking-wider text-muted-foreground">
            知识来源与工具
          </div>
          <div className="space-y-0.5">
            {items.map((it) => {
              const Icon = it.icon;
              return (
                <button
                  key={it.key}
                  type="button"
                  disabled={!it.onClick}
                  onClick={it.onClick}
                  className={`flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm transition-colors ${
                    it.onClick ? "cursor-pointer hover:bg-muted/60" : "cursor-not-allowed opacity-50"
                  }`}
                >
                  <Icon className="h-4 w-4 text-muted-foreground" />
                  <span className="flex-1 text-left">{it.label}</span>
                  {it.badge && (
                    <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                      {it.badge}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
          <button
            type="button"
            onClick={() => handleAction(() => router.push("/kb"))}
            className="mt-1 flex w-full items-center justify-between border-t border-border/40 px-2 py-1.5 text-xs text-primary transition-colors hover:opacity-80"
          >
            <span>查看全部</span>
            <span>›</span>
          </button>
        </div>
      )}
    </>
  );
}