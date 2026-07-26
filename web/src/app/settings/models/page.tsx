"use client";

import { useEffect, useState } from "react";
import { Check, Loader2, Plus, Settings as SettingsIcon, Trash2, X } from "lucide-react";

import DashboardLayout from "@/app/dashboard-layout";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import {
  type LlmModelInfo,
  type ModelId,
} from "@/lib/llm-models";

/**
 * 模型设置页(占位):
 * - 默认首选模型(单选)
 * - 内置模型(只读)
 * - 自定义模型 CRUD(占位:加到内存,刷新即丢)
 * 真实接入待 Phase 1 后端实现,改为调 /api/llm/*。
 */
export default function SettingsModelsPage() {
  const [customModels, setCustomModels] = useState<LlmModelInfo[]>([]);
  const [builtinModels, setBuiltinModels] = useState<LlmModelInfo[]>([]);
  const [preferred, setPreferred] = useState<ModelId>("");
  const [loading, setLoading] = useState(true);
  const [showAdd, setShowAdd] = useState(false);

  useEffect(() => {
    (async () => {
      try {
        const [custom, all, pref] = await Promise.all([
          api.getCustomModels() as Promise<LlmModelInfo[]>,
          api.getAvailableModels() as Promise<LlmModelInfo[]>,
          api.getPreferredModel(),
        ]);
        setCustomModels(custom);
        setBuiltinModels(all.filter((m) => m.isBuiltIn));
        if (pref) setPreferred(pref as ModelId);
      } catch (e) {
        console.error("加载模型设置失败", e);
      } finally {
        setLoading(false);
      }
    })();
  }, []);

  const handleSetPreferred = async (id: ModelId) => {
    setPreferred(id);
    try {
      await api.setPreferredModel(id);
    } catch (e) {
      console.error("保存首选失败", e);
    }
  };

  const handleDeleteCustom = async (id: string) => {
    if (!confirm("确认删除这个自定义模型?")) return;
    setCustomModels((prev) => prev.filter((m) => m.id !== id));
    try {
      await api.deleteCustomModel(id);
    } catch (e) {
      console.error("删除失败", e);
    }
  };

  const allModels = [...builtinModels, ...customModels];

  return (
    <DashboardLayout>
      <div className="flex-1 overflow-y-auto bg-background/40 px-6 py-6">
        <div className="mx-auto max-w-[920px] space-y-6">
          <header className="flex items-center gap-2">
            <SettingsIcon className="h-5 w-5 text-primary" />
            <div>
              <h1 className="text-lg font-semibold">模型设置</h1>
              <p className="text-xs text-muted-foreground">
                管理你的聊天模型。内置模型由系统统一配置，自定义模型仅对你自己可见。
              </p>
            </div>
          </header>

          {/* 默认首选 */}
          <Card>
            <CardHeader>
              <CardTitle className="text-base">默认首选模型</CardTitle>
              <CardDescription>对话时若未指定，使用此模型。</CardDescription>
            </CardHeader>
            <CardContent>
              {loading ? (
                <div className="flex items-center gap-2 text-sm text-muted-foreground">
                  <Loader2 className="h-4 w-4 animate-spin" /> 加载中…
                </div>
              ) : (
                <div className="space-y-1">
                  {allModels.map((m) => {
                    const selected = m.id === preferred;
                    return (
                      <button
                        key={m.id}
                        type="button"
                        disabled={!m.isConfigured}
                        onClick={() => handleSetPreferred(m.id)}
                        className={`flex w-full items-center gap-3 rounded-md border px-3 py-2 text-left text-sm transition-colors ${
                          selected
                            ? "border-primary/40 bg-primary/5"
                            : "border-border/60 hover:bg-muted/40"
                        } ${!m.isConfigured ? "opacity-50" : ""}`}
                      >
                        <span
                          className={`flex h-7 w-7 items-center justify-center rounded text-xs font-medium text-white ${
                            m.isBuiltIn
                              ? "bg-gradient-to-br from-indigo-500 to-purple-500"
                              : "bg-gradient-to-br from-emerald-500 to-teal-500"
                          }`}
                        >
                          {m.displayName.charAt(0)}
                        </span>
                        <div className="flex-1">
                          <div className="flex items-center gap-2">
                            <span className="font-medium">{m.displayName}</span>
                            {m.isNew && (
                              <span className="rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                                New
                              </span>
                            )}
                            {!m.isConfigured && (
                              <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                                未配置
                              </span>
                            )}
                          </div>
                          <div className="mt-0.5 text-xs text-muted-foreground">
                            {m.provider} · {m.modelName ?? "-"}
                          </div>
                        </div>
                        {selected && <Check className="h-4 w-4 text-primary" />}
                      </button>
                    );
                  })}
                </div>
              )}
            </CardContent>
          </Card>

          {/* 内置模型 */}
          <Card>
            <CardHeader>
              <CardTitle className="text-base">内置模型</CardTitle>
              <CardDescription>
                系统预置的模型，配置由管理员统一管理。如未配置，需联系管理员。
              </CardDescription>
            </CardHeader>
            <CardContent>
              <div className="space-y-2">
                {builtinModels.map((m) => (
                  <div
                    key={m.id}
                    className="rounded-md border border-border/60 px-3 py-2 text-sm"
                  >
                    <div className="flex items-center gap-2">
                      <span className="flex h-7 w-7 items-center justify-center rounded bg-gradient-to-br from-indigo-500 to-purple-500 text-xs font-medium text-white">
                        {m.displayName.charAt(0)}
                      </span>
                      <span className="font-medium">{m.displayName}</span>
                      {m.isNew && (
                        <span className="rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                          New
                        </span>
                      )}
                      {!m.isConfigured && (
                        <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                          未配置
                        </span>
                      )}
                    </div>
                    <div className="mt-1 grid grid-cols-2 gap-x-4 gap-y-0.5 pl-9 text-xs text-muted-foreground">
                      <div>Provider: {m.provider}</div>
                      <div>Model: {m.modelName}</div>
                      <div className="col-span-2 truncate">Base URL: {m.baseUrl}</div>
                    </div>
                  </div>
                ))}
              </div>
            </CardContent>
          </Card>

          {/* 自定义模型 */}
          <Card>
            <CardHeader className="flex-row items-start justify-between space-y-0">
              <div>
                <CardTitle className="text-base">自定义模型</CardTitle>
                <CardDescription>
                  添加你自己的模型（OpenAI 兼容 / Ollama / 自建网关）。仅对你自己可见。
                </CardDescription>
              </div>
              <Button
                size="sm"
                onClick={() => setShowAdd(true)}
                className="bg-[linear-gradient(90deg,rgba(37,99,235,1),rgba(147,51,234,1))] text-white hover:opacity-95"
              >
                <Plus className="mr-1 h-3.5 w-3.5" /> 添加自定义模型
              </Button>
            </CardHeader>
            <CardContent>
              {customModels.length === 0 ? (
                <div className="rounded-md border border-dashed border-border/60 px-4 py-6 text-center text-sm text-muted-foreground">
                  还没有自定义模型。点击右上&quot;添加自定义模型&quot;开始。
                </div>
              ) : (
                <div className="space-y-2">
                  {customModels.map((m) => (
                    <div
                      key={m.id}
                      className="flex items-center gap-3 rounded-md border border-border/60 px-3 py-2 text-sm"
                    >
                      <span className="flex h-7 w-7 items-center justify-center rounded bg-gradient-to-br from-emerald-500 to-teal-500 text-xs font-medium text-white">
                        {m.displayName.charAt(0)}
                      </span>
                      <div className="flex-1">
                        <div className="font-medium">{m.displayName}</div>
                        <div className="text-xs text-muted-foreground">
                          {m.provider} · {m.modelName ?? "-"}
                        </div>
                      </div>
                      <Button
                        variant="ghost"
                        size="icon"
                        className="h-8 w-8 text-muted-foreground hover:text-red-500"
                        onClick={() => handleDeleteCustom(m.id)}
                        title="删除"
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      </div>

      {showAdd && (
        <AddCustomModelDialog
          onClose={() => setShowAdd(false)}
          onAdd={async (model) => {
            const newModel = await api.addCustomModel(model);
            setCustomModels((prev) => [...prev, newModel as LlmModelInfo]);
            setShowAdd(false);
          }}
        />
      )}
    </DashboardLayout>
  );
}

// ===== 添加自定义模型弹窗(占位) =====

interface AddCustomModelDialogProps {
  onClose: () => void;
  onAdd: (model: Omit<LlmModelInfo, "id" | "isBuiltIn"> & { apiKey?: string }) => Promise<void>;
}

function AddCustomModelDialog({ onClose, onAdd }: AddCustomModelDialogProps) {
  const [label, setLabel] = useState("");
  const [provider, setProvider] = useState<"openai_compatible" | "ollama">("openai_compatible");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [modelName, setModelName] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const canSubmit =
    label.trim() && baseUrl.trim() && modelName.trim() && (provider === "ollama" || apiKey.trim());

  const handleSubmit = async () => {
    if (!canSubmit) return;
    setSubmitting(true);
    try {
      await onAdd({
        displayName: label.trim(),
        provider,
        baseUrl: baseUrl.trim(),
        modelName: modelName.trim(),
        apiKey: provider === "ollama" ? "" : apiKey.trim(),
        isConfigured: true,
      } as Omit<LlmModelInfo, "id" | "isBuiltIn"> & { apiKey?: string });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-sm">
      <div className="w-[480px] rounded-lg border border-border/70 bg-background p-5 shadow-2xl">
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-base font-semibold">添加自定义模型</h2>
          <button
            type="button"
            onClick={onClose}
            className="rounded-md p-1 text-muted-foreground hover:bg-muted"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-3 text-sm">
          <Field label="显示名" required>
            <input
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              placeholder="如:我的 GPT-4o"
              className="w-full rounded-md border border-input bg-background px-2 py-1.5 text-sm outline-none focus:border-primary"
            />
          </Field>

          <Field label="Provider" required>
            <select
              value={provider}
              onChange={(e) => setProvider(e.target.value as any)}
              className="w-full rounded-md border border-input bg-background px-2 py-1.5 text-sm outline-none focus:border-primary"
            >
              <option value="openai_compatible">OpenAI 兼容 (DeepSeek / GLM / Azure / 自建)</option>
              <option value="ollama">本地 Ollama</option>
            </select>
          </Field>

          <Field label="Base URL" required>
            <input
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder={provider === "ollama" ? "http://localhost:11434" : "https://api.example.com/v1"}
              className="w-full rounded-md border border-input bg-background px-2 py-1.5 text-sm outline-none focus:border-primary"
            />
          </Field>

          <Field label="API Key" required={provider !== "ollama"}>
            <input
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={provider === "ollama" ? "(本地 Ollama 不需要)" : "sk-..."}
              disabled={provider === "ollama"}
              type="password"
              className="w-full rounded-md border border-input bg-background px-2 py-1.5 text-sm outline-none focus:border-primary disabled:opacity-50"
            />
          </Field>

          <Field label="Model 名" required>
            <input
              value={modelName}
              onChange={(e) => setModelName(e.target.value)}
              placeholder="如:gpt-4o, deepseek-chat, llama3.2"
              className="w-full rounded-md border border-input bg-background px-2 py-1.5 text-sm outline-none focus:border-primary"
            />
          </Field>

          <div className="rounded-md border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-700">
            占位：API Key 当前仅在浏览器内存中保存（刷新即丢），真实接入后会用 Fernet 加密存到数据库。
          </div>
        </div>

        <div className="mt-5 flex items-center justify-end gap-2">
          <Button variant="ghost" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={!canSubmit || submitting}
            className="bg-[linear-gradient(90deg,rgba(37,99,235,1),rgba(147,51,234,1))] text-white hover:opacity-95"
          >
            {submitting ? <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" /> : null}
            保存
          </Button>
        </div>
      </div>
    </div>
  );
}

function Field({
  label,
  required,
  children,
}: {
  label: string;
  required?: boolean;
  children: React.ReactNode;
}) {
  return (
    <div>
      <label className="mb-1 block text-xs font-medium text-muted-foreground">
        {label}
        {required && <span className="ml-0.5 text-red-500">*</span>}
      </label>
      {children}
    </div>
  );
}