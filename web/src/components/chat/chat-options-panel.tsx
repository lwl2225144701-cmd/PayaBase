"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { Check, ChevronDown, Globe, Plus, Settings as SettingsIcon, Zap } from "lucide-react";
import * as Tabs from "@radix-ui/react-tabs";

import { type LlmModelInfo, type ModelId } from "@/lib/llm-models";

interface ChatOptionsPanelProps {
  webSearch: boolean;
  onWebSearchChange: (v: boolean) => void;
  thinkingMode: "fast" | "deep";
  onThinkingModeChange: (v: "fast" | "deep") => void;
  modelId: ModelId | null;
  onModelIdChange: (id: ModelId) => void;
  models: LlmModelInfo[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  disabled?: boolean;
}

/**
 * 输入区下方左侧的"选项"浮层：联网搜索 switch + 思考模式 tabs + 内置模型列表。
 * 浮层用 useState + click-outside,不走 Radix Popover（未安装）。
 */
export function ChatOptionsPanel({
  webSearch,
  onWebSearchChange,
  thinkingMode,
  onThinkingModeChange,
  modelId,
  onModelIdChange,
  models,
  open,
  onOpenChange,
  disabled,
}: ChatOptionsPanelProps) {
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

  const allModels = models;
  const currentModel = models.find((m) => m.id === modelId);
  const buttonLabel = currentModel?.shortName || currentModel?.displayName || "选择模型";

  return (
    <>
      <button
        type="button"
        disabled={disabled}
        onClick={() => onOpenChange(!open)}
        className="inline-flex items-center gap-1 rounded-md border border-border/70 bg-background/70 px-2 py-1 text-xs shadow-sm transition-colors hover:bg-background disabled:opacity-50"
        title="选择模型与选项"
      >
        <span className="font-medium text-foreground">{buttonLabel}</span>
        <ChevronDown className="h-3 w-3 opacity-60" />
      </button>

      {open && (
        <div
          ref={panelRef}
          className="absolute bottom-full left-0 z-40 mb-2 w-[300px] rounded-lg border border-border/70 bg-background/95 p-3 shadow-xl backdrop-blur"
        >
          {/* 联网搜索 */}
          <div className="flex items-center justify-between border-b border-border/40 pb-3">
            <div className="flex items-center gap-2 text-sm">
              <Globe className="h-4 w-4 text-muted-foreground" />
              <span>联网搜索</span>
            </div>
            <Switch checked={webSearch} onChange={onWebSearchChange} disabled={disabled} />
          </div>

          {/* 思考模式 */}
          <div className="border-b border-border/40 py-3">
            <div className="mb-2 flex items-center gap-2 text-sm">
              <Zap className="h-4 w-4 text-muted-foreground" />
              <span>思考模式</span>
            </div>
            <Tabs.Root
              value={thinkingMode}
              onValueChange={(v) => onThinkingModeChange(v as "fast" | "deep")}
            >
              <Tabs.List className="inline-flex rounded-md border border-border/60 bg-muted/40 p-0.5">
                {(["fast", "deep"] as const).map((v) => {
                  const label = v === "fast" ? "快速" : "深度";
                  return (
                    <Tabs.Trigger
                      key={v}
                      value={v}
                      disabled={disabled}
                      className={`rounded px-3 py-1 text-xs transition-colors data-[state=active]:bg-background data-[state=active]:shadow-sm ${
                        v === "deep" ? "ml-0.5" : ""
                      }`}
                    >
                      {label}
                    </Tabs.Trigger>
                  );
                })}
              </Tabs.List>
            </Tabs.Root>
          </div>

          {/* 内置模型列表 */}
          <div className="py-2">
            <div className="mb-1.5 text-xs text-muted-foreground">内置模型</div>
            <div className="space-y-0.5">
              {allModels.map((m) => {
                const selected = m.id === modelId;
                return (
                  <button
                    key={m.id}
                    type="button"
                    disabled={!m.isConfigured || disabled}
                    onClick={() => onModelIdChange(m.id)}
                    className={`flex w-full items-center gap-2 rounded px-1.5 py-1.5 text-sm transition-colors ${
                      selected
                        ? "bg-primary/10 text-foreground"
                        : "hover:bg-muted/60"
                    } ${!m.isConfigured ? "opacity-50" : ""}`}
                  >
                    <span
                      className={`flex h-5 w-5 items-center justify-center rounded text-[10px] font-medium text-white ${
                        m.isBuiltIn
                          ? "bg-gradient-to-br from-indigo-500 to-purple-500"
                          : "bg-gradient-to-br from-emerald-500 to-teal-500"
                      }`}
                    >
                      {m.displayName.charAt(0)}
                    </span>
                    <span className="flex-1 truncate text-left">{m.displayName}</span>
                    {m.isNew && (
                      <span className="rounded bg-primary/15 px-1 text-[10px] font-medium text-primary">
                        New
                      </span>
                    )}
                    {selected && <Check className="h-3.5 w-3.5 text-primary" />}
                  </button>
                );
              })}
            </div>
          </div>

          {/* 跳转设置 */}
          <button
            type="button"
            onClick={() => {
              onOpenChange(false);
              router.push("/settings/models");
            }}
            className="flex w-full items-center gap-2 border-t border-border/40 px-1.5 py-2 text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>设置首选与自定义模型</span>
            <SettingsIcon className="ml-auto h-3.5 w-3.5 opacity-50" />
          </button>
        </div>
      )}
    </>
  );
}

// ============ 内部小组件 ============

function Switch({
  checked,
  onChange,
  disabled,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative h-5 w-9 rounded-full transition-colors disabled:opacity-50 ${
        checked ? "bg-primary" : "bg-muted"
      }`}
    >
      <span
        className={`absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-transform ${
          checked ? "translate-x-[18px]" : "translate-x-0.5"
        }`}
      />
    </button>
  );
}

function SlidersIcon({ className }: { className?: string }) {
  // Lucide 没单独 sliders 的简化版,自己画一个三条横线 icon
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      <line x1="4" y1="6" x2="20" y2="6" />
      <line x1="4" y1="12" x2="14" y2="12" />
      <line x1="4" y1="18" x2="18" y2="18" />
      <circle cx="14" cy="6" r="1.5" fill="currentColor" />
      <circle cx="8" cy="12" r="1.5" fill="currentColor" />
      <circle cx="16" cy="18" r="1.5" fill="currentColor" />
    </svg>
  );
}