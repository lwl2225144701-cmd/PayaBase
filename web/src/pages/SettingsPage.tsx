import { useCallback, useEffect, useState } from "react";
import {
  CheckCircle2,
  Cpu,
  KeyRound,
  Loader2,
  Pencil,
  PlugZap,
  Plus,
  ShieldCheck,
  Star,
  Trash2,
  X,
  XCircle,
} from "lucide-react";
import { api, getAccessToken, setAccessToken } from "@/lib/api";
import type { ConnectionTestResult, ModelFormPayload, ModelView } from "@/types";
import { useToast } from "@/components/Toast";

interface ProviderPreset {
  name: string;
  provider: "openai_compatible" | "ollama";
  base_url: string;
  model_name: string;
}

const PRESETS: ProviderPreset[] = [
  { name: "DeepSeek", provider: "openai_compatible", base_url: "https://api.deepseek.com/v1", model_name: "deepseek-chat" },
  { name: "OpenAI", provider: "openai_compatible", base_url: "https://api.openai.com/v1", model_name: "gpt-4o-mini" },
  { name: "智谱 GLM", provider: "openai_compatible", base_url: "https://open.bigmodel.cn/api/paas/v4", model_name: "glm-4-flash" },
  { name: "通义千问", provider: "openai_compatible", base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1", model_name: "qwen-plus" },
  { name: "SiliconFlow", provider: "openai_compatible", base_url: "https://api.siliconflow.cn/v1", model_name: "Qwen/Qwen2.5-7B-Instruct" },
  { name: "本地 Ollama", provider: "ollama", base_url: "http://127.0.0.1:11434", model_name: "qwen2.5:7b" },
];

export function SettingsPage() {
  const { toast } = useToast();
  const [models, setModels] = useState<ModelView[]>([]);
  const [loading, setLoading] = useState(true);
  const [testingId, setTestingId] = useState<string>("");
  const [testResults, setTestResults] = useState<Record<string, ConnectionTestResult>>({});

  // Modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<ModelView | null>(null);
  const [label, setLabel] = useState("");
  const [provider, setProvider] = useState<"openai_compatible" | "ollama">("openai_compatible");
  const [baseURL, setBaseURL] = useState("https://api.deepseek.com/v1");
  const [apiKey, setApiKey] = useState("");
  const [modelName, setModelName] = useState("deepseek-chat");
  const [isDefault, setIsDefault] = useState(false);
  const [saving, setSaving] = useState(false);
  const [inlineTesting, setInlineTesting] = useState(false);
  const [inlineTestRes, setInlineTestRes] = useState<ConnectionTestResult | null>(null);

  // Optional access token
  const [tokenInput, setTokenInput] = useState(() => getAccessToken());

  const loadModels = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listModels();
      setModels(list);
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载模型列表失败", "error");
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    void loadModels();
  }, [loadModels]);

  const openCreate = (preset?: ProviderPreset) => {
    setEditing(null);
    setLabel(preset ? preset.name : "");
    setProvider(preset?.provider ?? "openai_compatible");
    setBaseURL(preset?.base_url ?? "https://api.deepseek.com/v1");
    setModelName(preset?.model_name ?? "deepseek-chat");
    setApiKey("");
    setIsDefault(models.length === 0);
    setInlineTestRes(null);
    setModalOpen(true);
  };

  const openEdit = (m: ModelView) => {
    setEditing(m);
    setLabel(m.label);
    setProvider(m.provider);
    setBaseURL(m.base_url);
    setModelName(m.model_name);
    setApiKey("");
    setIsDefault(m.is_default);
    setInlineTestRes(null);
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!label.trim() || !modelName.trim()) {
      toast("请填写显示名称和模型名称", "error");
      return;
    }
    if (!editing && provider === "openai_compatible" && !apiKey.trim()) {
      toast("OpenAI 兼容接口需要填写 API Key", "error");
      return;
    }

    const payload: ModelFormPayload = {
      label: label.trim(),
      provider,
      base_url: baseURL.trim(),
      model_name: modelName.trim(),
      is_default: isDefault,
    };
    if (!editing || apiKey.trim() !== "") {
      payload.api_key = apiKey.trim();
    }

    setSaving(true);
    try {
      if (editing) {
        await api.updateModel(editing.id, payload);
        toast("模型配置已更新", "success");
      } else {
        await api.createModel(payload);
        toast("模型配置已加密保存", "success");
      }
      setModalOpen(false);
      await loadModels();
    } catch (err) {
      toast(err instanceof Error ? err.message : "保存失败", "error");
    } finally {
      setSaving(false);
    }
  };

  const handleInlineTest = async () => {
    setInlineTesting(true);
    setInlineTestRes(null);
    try {
      const res = await api.testInlineModel({
        label: label || "probe",
        provider,
        base_url: baseURL.trim(),
        api_key: apiKey.trim(),
        model_name: modelName.trim(),
      });
      setInlineTestRes(res);
    } catch (err) {
      setInlineTestRes({
        ok: false,
        message: err instanceof Error ? err.message : "测试失败",
        latency_ms: 0,
      });
    } finally {
      setInlineTesting(false);
    }
  };

  const handleTestSaved = async (m: ModelView) => {
    setTestingId(m.id);
    try {
      const res = await api.testSavedModel(m.id);
      setTestResults((prev) => ({ ...prev, [m.id]: res }));
      toast(
        res.ok ? `${m.label} 联通成功（${res.latency_ms}ms）` : `${m.label} 联通失败：${res.message}`,
        res.ok ? "success" : "error"
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : "测试失败", "error");
    } finally {
      setTestingId("");
    }
  };

  const handleSetDefault = async (m: ModelView) => {
    try {
      await api.setDefaultModel(m.id);
      await loadModels();
      toast(`已将「${m.label}」设为默认模型`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "设置默认失败", "error");
    }
  };

  const handleDelete = async (m: ModelView) => {
    try {
      await api.deleteModel(m.id);
      await loadModels();
      toast(`已删除「${m.label}」`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  const savedModels = models.filter((m) => m.source === "saved");
  const ollamaModels = models.filter((m) => m.source === "ollama");

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center justify-between border-b border-slate-200/80 px-6 py-4">
        <div>
          <h1 className="text-lg font-semibold text-slate-900">模型设置</h1>
          <p className="text-xs text-slate-500">
            API Key 使用 AES-256-GCM 加密保存在本地 SQLite，绝不以明文返回前端
          </p>
        </div>
        <button
          type="button"
          onClick={() => openCreate()}
          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700"
        >
          <Plus className="h-4 w-4" />
          <span>添加模型</span>
        </button>
      </header>

      <div className="scrollbar-thin flex-1 overflow-y-auto p-6">
        <div className="mx-auto max-w-4xl space-y-6">
          {/* Quick Presets */}
          <section className="rounded-xl border border-slate-200/80 bg-slate-50/60 p-4">
            <div className="mb-2.5 text-xs font-semibold text-slate-700">快速添加常用模型</div>
            <div className="flex flex-wrap gap-2">
              {PRESETS.map((p) => (
                <button
                  key={p.name}
                  type="button"
                  onClick={() => openCreate(p)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 shadow-xs transition hover:border-indigo-300 hover:text-indigo-700"
                >
                  <Plus className="h-3 w-3 text-indigo-500" />
                  <span>{p.name}</span>
                </button>
              ))}
            </div>
          </section>

          {/* Saved Models */}
          <section>
            <h2 className="mb-3 text-sm font-semibold text-slate-800">
              已保存模型（{savedModels.length}）
            </h2>

            {loading ? (
              <div className="h-24 animate-pulse rounded-xl bg-slate-100" />
            ) : savedModels.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-300 bg-white p-8 text-center text-xs text-slate-500">
                暂未保存自定义模型，点击上方快捷预设或「添加模型」即可配置。
              </div>
            ) : (
              <div className="space-y-2.5">
                {savedModels.map((m) => {
                  const testRes = testResults[m.id];
                  return (
                    <div
                      key={m.id}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 shadow-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-semibold text-slate-900">{m.label}</span>
                          {m.is_default && (
                            <span className="inline-flex items-center gap-1 rounded-full bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-700">
                              <Star className="h-3 w-3 fill-indigo-600" />
                              默认
                            </span>
                          )}
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                            {m.provider}
                          </span>
                          {m.has_api_key && (
                            <span className="inline-flex items-center gap-1 text-[11px] text-emerald-700">
                              <ShieldCheck className="h-3 w-3" />
                              已加密 Key
                            </span>
                          )}
                        </div>
                        <div className="mt-1 truncate font-mono text-xs text-slate-500">
                          {m.model_name} · {m.base_url}
                        </div>
                        {testRes && (
                          <div
                            className={[
                              "mt-1.5 inline-flex items-center gap-1 text-xs",
                              testRes.ok ? "text-emerald-700" : "text-red-600",
                            ].join(" ")}
                          >
                            {testRes.ok ? (
                              <CheckCircle2 className="h-3.5 w-3.5" />
                            ) : (
                              <XCircle className="h-3.5 w-3.5" />
                            )}
                            <span>
                              {testRes.ok ? `联通成功 (${testRes.latency_ms}ms)` : testRes.message}
                            </span>
                          </div>
                        )}
                      </div>

                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          disabled={testingId === m.id}
                          onClick={() => void handleTestSaved(m)}
                          className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                        >
                          {testingId === m.id ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <PlugZap className="h-3.5 w-3.5 text-indigo-600" />
                          )}
                          <span>测试</span>
                        </button>
                        {!m.is_default && (
                          <button
                            type="button"
                            onClick={() => void handleSetDefault(m)}
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-indigo-50 hover:text-indigo-700"
                          >
                            设为默认
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => openEdit(m)}
                          className="rounded-lg border border-slate-200 p-1.5 text-slate-500 hover:bg-slate-50 hover:text-slate-900"
                          title="编辑"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDelete(m)}
                          className="rounded-lg border border-slate-200 p-1.5 text-slate-500 hover:bg-red-50 hover:text-red-600"
                          title="删除"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          {/* Auto-discovered Ollama */}
          <section>
            <div className="mb-3 flex items-center gap-2">
              <Cpu className="h-4 w-4 text-slate-500" />
              <h2 className="text-sm font-semibold text-slate-800">
                本机 Ollama 自动发现（{ollamaModels.length}）
              </h2>
            </div>

            {ollamaModels.length === 0 ? (
              <div className="rounded-xl border border-slate-200/80 bg-slate-50/60 px-4 py-3 text-xs text-slate-500">
                未检测到本机运行中的 Ollama 模型（或已全部保存至上方列表）。启动本地 Ollama 后刷新页面即可自动识别。
              </div>
            ) : (
              <div className="space-y-2">
                {ollamaModels.map((m) => (
                  <div
                    key={m.id}
                    className="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white px-4 py-3"
                  >
                    <div>
                      <div className="text-sm font-medium text-slate-900">{m.label}</div>
                      <div className="font-mono text-xs text-slate-400">{m.base_url}</div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        disabled={testingId === m.id}
                        onClick={() => void handleTestSaved(m)}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-50"
                      >
                        {testingId === m.id ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <PlugZap className="h-3.5 w-3.5 text-indigo-600" />
                        )}
                        <span>测试</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleSetDefault(m)}
                        className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-indigo-50 hover:text-indigo-700"
                      >
                        设为默认
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Optional Access Token */}
          <section className="rounded-xl border border-slate-200/80 bg-white p-4">
            <div className="flex items-center gap-2 text-xs font-semibold text-slate-700">
              <KeyRound className="h-3.5 w-3.5 text-slate-500" />
              <span>服务端访问口令（可选）</span>
            </div>
            <p className="mt-1 text-xs text-slate-500">
              仅当服务端启用了 <code className="rounded bg-slate-100 px-1">PAYABASE_ACCESS_TOKEN</code>{" "}
              时需要填写；本地运行留空即可。
            </p>
            <div className="mt-2.5 flex gap-2">
              <input
                type="password"
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                placeholder="输入 Bearer Token（留空表示不使用）"
                className="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-indigo-400"
              />
              <button
                type="button"
                onClick={() => {
                  setAccessToken(tokenInput);
                  toast("访问口令已更新", "success");
                  void loadModels();
                }}
                className="rounded-lg border border-slate-200 px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                保存口令
              </button>
            </div>
          </section>
        </div>
      </div>

      {/* Add / Edit Model Modal */}
      {modalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-xs"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-lg rounded-xl border border-slate-200 bg-white p-5 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between">
              <h2 className="text-base font-semibold text-slate-900">
                {editing ? "编辑模型配置" : "添加模型"}
              </h2>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="rounded p-1 text-slate-400 hover:bg-slate-100"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form onSubmit={(e) => void handleSave(e)} className="space-y-3.5 text-sm">
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-700">显示名称 *</label>
                  <input
                    type="text"
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                    placeholder="如：我的 DeepSeek"
                    className="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs outline-none focus:border-indigo-400"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-700">协议类型</label>
                  <select
                    value={provider}
                    onChange={(e) => setProvider(e.target.value as "openai_compatible" | "ollama")}
                    className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-indigo-400"
                  >
                    <option value="openai_compatible">OpenAI 兼容接口</option>
                    <option value="ollama">本地 Ollama</option>
                  </select>
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-slate-700">Base URL *</label>
                <input
                  type="text"
                  value={baseURL}
                  onChange={(e) => setBaseURL(e.target.value)}
                  placeholder="https://api.deepseek.com/v1"
                  className="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono text-xs outline-none focus:border-indigo-400"
                />
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-slate-700">Model Name *</label>
                <input
                  type="text"
                  value={modelName}
                  onChange={(e) => setModelName(e.target.value)}
                  placeholder="deepseek-chat / gpt-4o-mini / qwen2.5:7b"
                  className="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono text-xs outline-none focus:border-indigo-400"
                />
              </div>

              {provider === "openai_compatible" && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-700">
                    API Key {editing ? "（留空保持原加密密钥不变）" : "*"}
                  </label>
                  <input
                    type="password"
                    value={apiKey}
                    onChange={(e) => setApiKey(e.target.value)}
                    placeholder={editing ? "留空不修改" : "sk-..."}
                    className="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono text-xs outline-none focus:border-indigo-400"
                  />
                </div>
              )}

              <label className="flex items-center gap-2 text-xs text-slate-600">
                <input
                  type="checkbox"
                  checked={isDefault}
                  onChange={(e) => setIsDefault(e.target.checked)}
                  className="rounded border-slate-300 text-indigo-600"
                />
                <span>设为默认对话模型</span>
              </label>

              {inlineTestRes && (
                <div
                  className={[
                    "rounded-lg border px-3 py-2 text-xs",
                    inlineTestRes.ok
                      ? "border-emerald-200 bg-emerald-50 text-emerald-800"
                      : "border-red-200 bg-red-50 text-red-700",
                  ].join(" ")}
                >
                  {inlineTestRes.ok
                    ? `✓ 联通测试通过（${inlineTestRes.latency_ms}ms）`
                    : `✕ 联通失败：${inlineTestRes.message}`}
                </div>
              )}

              <div className="flex items-center justify-between pt-2">
                <button
                  type="button"
                  disabled={inlineTesting}
                  onClick={() => void handleInlineTest()}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                >
                  {inlineTesting ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <PlugZap className="h-3.5 w-3.5 text-indigo-600" />
                  )}
                  <span>先测联通性</span>
                </button>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => setModalOpen(false)}
                    className="rounded-lg border border-slate-200 px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
                  >
                    取消
                  </button>
                  <button
                    type="submit"
                    disabled={saving}
                    className="rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-50"
                  >
                    {saving ? "保存中..." : "保存"}
                  </button>
                </div>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
