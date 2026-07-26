"use client";

import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { Check, ChevronDown, Settings as SettingsIcon } from "lucide-react";
import { useRouter } from "next/navigation";

import { BUILTIN_MODELS, type LlmModelInfo, type ModelId } from "@/lib/llm-models";

interface ModelSelectorProps {
  value: ModelId | null;
  customModels: LlmModelInfo[];
  onChange: (id: ModelId) => void;
  disabled?: boolean;
}

/**
 * 模型选择器 chip(占位)。
 * 真实接入后:onChange 走偏好持久化 + 请求级 model_id。
 */
export function ModelSelector({ value, customModels, onChange, disabled }: ModelSelectorProps) {
  const router = useRouter();
  const allModels = [...BUILTIN_MODELS, ...customModels];
  const current = allModels.find((m) => m.id === value) ?? BUILTIN_MODELS[0];
  const label = current?.shortName || current?.displayName || "选择模型";

  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          disabled={disabled}
          className="inline-flex items-center gap-1 rounded-md border border-border/70 bg-background/70 px-2 py-1 text-xs shadow-sm transition-colors hover:bg-background disabled:opacity-50"
          title="选择模型"
        >
          <span className="font-medium text-foreground">{label}</span>
          {current?.isNew && (
            <span className="ml-0.5 rounded bg-primary/15 px-1 text-[10px] font-medium text-primary">
              New
            </span>
          )}
          <ChevronDown className="h-3 w-3 opacity-60" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="start"
          sideOffset={6}
          className="z-50 min-w-[240px] rounded-md border border-border/70 bg-background/95 p-1 shadow-lg backdrop-blur"
        >
          <div className="px-2 py-1 text-[10px] uppercase tracking-wider text-muted-foreground">
            内置模型
          </div>
          {BUILTIN_MODELS.map((m) => {
            const selected = m.id === value;
            return (
              <DropdownMenu.Item
                key={m.id}
                disabled={!m.isConfigured}
                onSelect={() => onChange(m.id)}
                className={`flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm outline-none transition-colors ${
                  selected ? "bg-primary/10 text-foreground" : "hover:bg-muted/60"
                } ${!m.isConfigured ? "opacity-50" : ""}`}
              >
                <span className="flex h-5 w-5 items-center justify-center rounded bg-gradient-to-br from-indigo-500 to-purple-500 text-[10px] font-medium text-white">
                  {m.displayName.charAt(0)}
                </span>
                <span className="flex-1 truncate">{m.displayName}</span>
                {m.isNew && (
                  <span className="rounded bg-primary/15 px-1 text-[10px] font-medium text-primary">
                    New
                  </span>
                )}
                {selected && <Check className="h-3.5 w-3.5 text-primary" />}
                {!m.isConfigured && (
                  <span className="text-[10px] text-muted-foreground">未配置</span>
                )}
              </DropdownMenu.Item>
            );
          })}

          {customModels.length > 0 && (
            <>
              <DropdownMenu.Separator className="my-1 h-px bg-border/60" />
              <div className="px-2 py-1 text-[10px] uppercase tracking-wider text-muted-foreground">
                自定义模型
              </div>
              {customModels.map((m) => {
                const selected = m.id === value;
                return (
                  <DropdownMenu.Item
                    key={m.id}
                    onSelect={() => onChange(m.id)}
                    className={`flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm outline-none transition-colors ${
                      selected ? "bg-primary/10 text-foreground" : "hover:bg-muted/60"
                    }`}
                  >
                    <span className="flex h-5 w-5 items-center justify-center rounded bg-gradient-to-br from-emerald-500 to-teal-500 text-[10px] font-medium text-white">
                      {m.displayName.charAt(0)}
                    </span>
                    <span className="flex-1 truncate">{m.displayName}</span>
                    {selected && <Check className="h-3.5 w-3.5 text-primary" />}
                  </DropdownMenu.Item>
                );
              })}
            </>
          )}

          <DropdownMenu.Separator className="my-1 h-px bg-border/60" />
          <DropdownMenu.Item
            onSelect={() => router.push("/settings/models")}
            className="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm outline-none transition-colors hover:bg-muted/60"
          >
            <SettingsIcon className="h-3.5 w-3.5 text-muted-foreground" />
            <span>+ 设置首选与自定义模型</span>
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}