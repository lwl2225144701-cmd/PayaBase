import { useCallback, useEffect, useState } from "react";
import {
  CheckCircle2,
  Cpu,
  FileScan,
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
import { useI18n } from "@/lib/i18n";
import type {
  ConnectionTestResult,
  ModelFormPayload,
  ModelView,
  PDFParserMode,
  PDFParserSettings,
} from "@/types";
import { useToast } from "./Toast";

interface ProviderPreset {
  nameZh: string;
  nameEn: string;
  provider: "openai_compatible" | "ollama";
  base_url: string;
  model_name: string;
}

const PRESETS: ProviderPreset[] = [
  { nameZh: "DeepSeek-V3", nameEn: "DeepSeek-V3", provider: "openai_compatible", base_url: "https://api.deepseek.com/v1", model_name: "deepseek-chat" },
  { nameZh: "OpenAI", nameEn: "OpenAI", provider: "openai_compatible", base_url: "https://api.openai.com/v1", model_name: "gpt-4o-mini" },
  { nameZh: "智谱 GLM", nameEn: "Zhipu GLM", provider: "openai_compatible", base_url: "https://open.bigmodel.cn/api/paas/v4", model_name: "glm-4-flash" },
  { nameZh: "通义千问", nameEn: "Qwen", provider: "openai_compatible", base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1", model_name: "qwen-plus" },
  { nameZh: "SiliconFlow", nameEn: "SiliconFlow", provider: "openai_compatible", base_url: "https://api.siliconflow.cn/v1", model_name: "Qwen/Qwen2.5-7B-Instruct" },
  { nameZh: "本地 Ollama", nameEn: "Local Ollama", provider: "ollama", base_url: "http://127.0.0.1:11434", model_name: "qwen2.5:7b" },
];

interface SettingsModalProps {
  open: boolean;
  onClose: () => void;
  onModelsUpdated: () => Promise<void>;
}

export function SettingsModal({ open, onClose, onModelsUpdated }: SettingsModalProps) {
  const { toast } = useToast();
  const { locale, t } = useI18n();
  const [models, setModels] = useState<ModelView[]>([]);
  const [loading, setLoading] = useState(false);
  const [testingId, setTestingId] = useState("");
  const [testResults, setTestResults] = useState<Record<string, ConnectionTestResult>>({});

  // Sub-form state
  const [formOpen, setFormOpen] = useState(false);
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

  const [tokenInput, setTokenInput] = useState(() => getAccessToken());

  // Pluggable PDF Parser state
  const [pdfCfg, setPdfCfg] = useState<PDFParserSettings | null>(null);
  const [pdfMode, setPdfMode] = useState<PDFParserMode>("builtin");
  const [pdfEndpoint, setPdfEndpoint] = useState("");
  const [pdfModelName, setPdfModelName] = useState("");
  const [pdfApiKey, setPdfApiKey] = useState("");
  const [pdfMaxPages, setPdfMaxPages] = useState(12);
  const [pdfSaving, setPdfSaving] = useState(false);
  const [pdfTesting, setPdfTesting] = useState(false);
  const [pdfTestRes, setPdfTestRes] = useState<ConnectionTestResult | null>(null);

  const loadModels = useCallback(async () => {
    setLoading(true);
    try {
      const [list, pdfSettings] = await Promise.all([
        api.listModels(),
        api.getPDFParserSettings().catch(() => null),
      ]);
      setModels(list);
      if (pdfSettings) {
        setPdfCfg(pdfSettings);
        setPdfMode(pdfSettings.mode);
        setPdfEndpoint(pdfSettings.endpoint);
        setPdfModelName(pdfSettings.model_name);
        setPdfMaxPages(pdfSettings.max_pages || 12);
        setPdfApiKey("");
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errLoadModels, "error");
    } finally {
      setLoading(false);
    }
  }, [toast, t.errLoadModels]);

  useEffect(() => {
    if (!open) return;
    void loadModels();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (formOpen) setFormOpen(false);
        else onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, formOpen, onClose, loadModels]);

  if (!open) return null;

  const openCreate = (preset?: ProviderPreset) => {
    setEditing(null);
    setLabel(preset ? (locale === "zh" ? preset.nameZh : preset.nameEn) : "");
    setProvider(preset?.provider ?? "openai_compatible");
    setBaseURL(preset?.base_url ?? "https://api.deepseek.com/v1");
    setModelName(preset?.model_name ?? "deepseek-chat");
    setApiKey("");
    setIsDefault(models.filter((m) => m.source === "saved").length === 0);
    setInlineTestRes(null);
    setFormOpen(true);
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
    setFormOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!label.trim() || !modelName.trim()) {
      toast(t.errModelFieldsRequired, "error");
      return;
    }
    if (!editing && provider === "openai_compatible" && !apiKey.trim()) {
      toast(t.errApiKeyRequired, "error");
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
        toast(t.toastModelUpdated, "success");
      } else {
        await api.createModel(payload);
        toast(t.toastModelSaved, "success");
      }
      setFormOpen(false);
      await loadModels();
      await onModelsUpdated();
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errSaveFailed, "error");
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
        message: err instanceof Error ? err.message : t.errTestFailed,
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
        res.ok ? t.toastConnSuccess(m.label, res.latency_ms) : t.toastConnFail(m.label, res.message),
        res.ok ? "success" : "error"
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errTestFailed, "error");
    } finally {
      setTestingId("");
    }
  };

  const handleSetDefault = async (m: ModelView) => {
    try {
      await api.setDefaultModel(m.id);
      await loadModels();
      await onModelsUpdated();
      toast(t.toastDefaultSet(m.label), "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errSetDefaultFailed, "error");
    }
  };

  const handleDelete = async (m: ModelView) => {
    try {
      await api.deleteModel(m.id);
      await loadModels();
      await onModelsUpdated();
      toast(t.toastDeleted(m.label), "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errDeleteFailed, "error");
    }
  };

  const handleSavePDFParser = async () => {
    setPdfSaving(true);
    setPdfTestRes(null);
    try {
      const saved = await api.updatePDFParserSettings({
        mode: pdfMode,
        endpoint: pdfEndpoint.trim(),
        model_name: pdfModelName.trim(),
        max_pages: pdfMaxPages,
        timeout_sec: 120,
        ...(pdfApiKey.trim() !== "" ? { api_key: pdfApiKey.trim() } : {}),
      });
      setPdfCfg(saved);
      setPdfApiKey("");
      toast(
        locale === "zh"
          ? `PDF 解析引擎已切换为 ${
              saved.mode === "builtin"
                ? "内置纯 Go"
                : saved.mode === "mineru"
                  ? "MinerU / Docling"
                  : "视觉模型 VLM"
            }`
          : `PDF parser updated (${saved.mode})`,
        "success"
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errSaveFailed, "error");
    } finally {
      setPdfSaving(false);
    }
  };

  const handleTestPDFParser = async () => {
    setPdfTesting(true);
    setPdfTestRes(null);
    try {
      const res = await api.testPDFParserSettings({
        mode: pdfMode,
        endpoint: pdfEndpoint.trim(),
        model_name: pdfModelName.trim(),
        max_pages: pdfMaxPages,
        timeout_sec: 120,
        ...(pdfApiKey.trim() !== "" ? { api_key: pdfApiKey.trim() } : {}),
      });
      setPdfTestRes(res);
    } catch (err) {
      setPdfTestRes({
        ok: false,
        message: err instanceof Error ? err.message : t.errTestFailed,
        latency_ms: 0,
      });
    } finally {
      setPdfTesting(false);
    }
  };

  const savedModels = models.filter((m) => m.source === "saved");
  const ollamaModels = models.filter((m) => m.source === "ollama");

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/35 p-4 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="animate-pop-in flex max-h-[86vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-line bg-surface shadow-float dark:bg-[#1C1C20]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-line px-6 py-4">
          <div>
            <h2 className="text-[16px] font-bold text-ink">{t.settingsTitle}</h2>
            <p className="mt-0.5 text-xs text-ink-muted">{t.settingsDesc}</p>
          </div>
          <div className="flex items-center gap-2">
            {!formOpen && (
              <button
                type="button"
                onClick={() => openCreate()}
                className="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>{t.addModel}</span>
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg p-1.5 text-ink-muted hover:bg-subtle hover:text-ink"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        <div className="scrollbar-thin flex-1 overflow-y-auto p-6 space-y-5">
          {formOpen ? (
            <form onSubmit={(e) => void handleSave(e)} className="space-y-4">
              <div className="flex items-center justify-between">
                <h3 className="text-sm font-bold text-ink">
                  {editing ? t.editModelTitle : t.createModelTitle}
                </h3>
                <button
                  type="button"
                  onClick={() => setFormOpen(false)}
                  className="text-xs text-ink-muted hover:text-ink"
                >
                  {t.backToList}
                </button>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-ink-secondary">
                    {t.labelField}
                  </label>
                  <input
                    type="text"
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                    placeholder={t.labelPlaceholder}
                    className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-ink-secondary">
                    {t.providerField}
                  </label>
                  <select
                    value={provider}
                    onChange={(e) => setProvider(e.target.value as "openai_compatible" | "ollama")}
                    className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                  >
                    <option value="openai_compatible">{t.providerOpenAI}</option>
                    <option value="ollama">{t.providerOllama}</option>
                  </select>
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  Base URL *
                </label>
                <input
                  type="text"
                  value={baseURL}
                  onChange={(e) => setBaseURL(e.target.value)}
                  placeholder="https://api.deepseek.com/v1"
                  className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                />
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  Model Name *
                </label>
                <input
                  type="text"
                  value={modelName}
                  onChange={(e) => setModelName(e.target.value)}
                  placeholder="deepseek-chat / gpt-4o-mini / qwen2.5:7b"
                  className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                />
              </div>

              {provider === "openai_compatible" && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-ink-secondary">
                    {t.apiKeyField} {editing ? t.apiKeyKeepHint : "*"}
                  </label>
                  <input
                    type="password"
                    value={apiKey}
                    onChange={(e) => setApiKey(e.target.value)}
                    placeholder={editing ? t.apiKeyKeepPlaceholder : "sk-..."}
                    className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                  />
                </div>
              )}

              <label className="flex items-center gap-2 text-xs text-ink-secondary">
                <input
                  type="checkbox"
                  checked={isDefault}
                  onChange={(e) => setIsDefault(e.target.checked)}
                  className="rounded border-line-strong accent-[rgb(var(--accent))]"
                />
                <span>{t.setDefaultCheck}</span>
              </label>

              {inlineTestRes && (
                <div
                  className={[
                    "rounded-xl border px-3 py-2 text-xs",
                    inlineTestRes.ok
                      ? "border-aligned-border bg-aligned-soft text-aligned"
                      : "border-conflict-border bg-conflict-soft text-conflict",
                  ].join(" ")}
                >
                  {inlineTestRes.ok
                    ? t.inlineConnPass(inlineTestRes.latency_ms)
                    : t.inlineConnFail(inlineTestRes.message)}
                </div>
              )}

              <div className="flex items-center justify-between pt-2">
                <button
                  type="button"
                  disabled={inlineTesting}
                  onClick={() => void handleInlineTest()}
                  className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-surface px-3.5 py-2 text-xs font-medium text-ink-secondary hover:text-ink disabled:opacity-50"
                >
                  {inlineTesting ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <PlugZap className="h-3.5 w-3.5 text-accent" />
                  )}
                  <span>{t.testConnFirst}</span>
                </button>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => setFormOpen(false)}
                    className="rounded-xl border border-line px-4 py-2 text-xs font-medium text-ink-secondary hover:bg-subtle"
                  >
                    {t.cancel}
                  </button>
                  <button
                    type="submit"
                    disabled={saving}
                    className="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card hover:bg-accent-hover disabled:opacity-50"
                  >
                    {saving ? t.saving : t.save}
                  </button>
                </div>
              </div>
            </form>
          ) : (
            <>
              {/* Quick Presets */}
              <div className="rounded-xl border border-line bg-subtle/40 p-3.5 dark:bg-[#141416]">
                <div className="mb-2 text-xs font-semibold text-ink">{t.quickPresets}</div>
                <div className="flex flex-wrap gap-1.5">
                  {PRESETS.map((p) => {
                    const presetName = locale === "zh" ? p.nameZh : p.nameEn;
                    return (
                      <button
                        key={p.nameEn}
                        type="button"
                        onClick={() => openCreate(p)}
                        className="inline-flex items-center gap-1 rounded-lg border border-line bg-surface px-2.5 py-1 text-xs font-medium text-ink-secondary transition hover:border-accent-border hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8] dark:hover:text-[#F4F4F5]"
                      >
                        <Plus className="h-3 w-3 text-accent" />
                        <span>{presetName}</span>
                      </button>
                    );
                  })}
                </div>
              </div>

              {/* Saved Models */}
              <div>
                <h3 className="mb-2.5 text-xs font-bold uppercase tracking-wider text-ink-muted">
                  {t.savedModelsCount(savedModels.length)}
                </h3>
                {loading ? (
                  <div className="h-20 animate-pulse rounded-xl bg-subtle" />
                ) : savedModels.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-line-strong py-6 text-center text-xs text-ink-muted">
                    {t.noSavedModels}
                  </div>
                ) : (
                  <div className="space-y-2">
                    {savedModels.map((m) => {
                      const testRes = testResults[m.id];
                      return (
                        <div
                          key={m.id}
                          className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-line bg-surface p-3.5"
                        >
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="text-[13.5px] font-semibold text-ink">{m.label}</span>
                              {m.is_default && (
                                <span className="inline-flex items-center gap-1 rounded-full bg-accent-soft px-2 py-0.5 text-[10.5px] font-semibold text-accent">
                                  <Star className="h-2.5 w-2.5 fill-current" />
                                  {t.defaultBadge}
                                </span>
                              )}
                              {m.has_api_key && (
                                <span className="inline-flex items-center gap-0.5 text-[11px] text-aligned">
                                  <ShieldCheck className="h-3 w-3" />
                                  {t.encryptedBadge}
                                </span>
                              )}
                            </div>
                            <div className="mt-0.5 truncate font-mono text-[11.5px] text-ink-muted">
                              {m.model_name} · {m.base_url}
                            </div>
                            {testRes && (
                              <div
                                className={`mt-1 inline-flex items-center gap-1 text-[11.5px] ${
                                  testRes.ok ? "text-aligned" : "text-conflict"
                                }`}
                              >
                                {testRes.ok ? (
                                  <CheckCircle2 className="h-3 w-3" />
                                ) : (
                                  <XCircle className="h-3 w-3" />
                                )}
                                <span>
                                  {testRes.ok
                                    ? t.connSuccessShort(testRes.latency_ms)
                                    : testRes.message}
                                </span>
                              </div>
                            )}
                          </div>
                          <div className="flex items-center gap-1">
                            <button
                              type="button"
                              disabled={testingId === m.id}
                              onClick={() => void handleTestSaved(m)}
                              className="inline-flex items-center gap-1 rounded-lg border border-line px-2 py-1 text-xs text-ink-secondary hover:text-ink"
                            >
                              {testingId === m.id ? (
                                <Loader2 className="h-3 w-3 animate-spin" />
                              ) : (
                                <PlugZap className="h-3 w-3 text-accent" />
                              )}
                              <span>{t.testBtn}</span>
                            </button>
                            {!m.is_default && (
                              <button
                                type="button"
                                onClick={() => void handleSetDefault(m)}
                                className="rounded-lg border border-line px-2 py-1 text-xs text-ink-secondary hover:border-accent-border hover:text-accent"
                              >
                                {t.setDefaultBtn}
                              </button>
                            )}
                            <button
                              type="button"
                              onClick={() => openEdit(m)}
                              className="rounded-lg p-1.5 text-ink-muted hover:bg-subtle hover:text-ink"
                              title={t.edit}
                            >
                              <Pencil className="h-3.5 w-3.5" />
                            </button>
                            <button
                              type="button"
                              onClick={() => void handleDelete(m)}
                              className="rounded-lg p-1.5 text-ink-muted hover:bg-conflict-soft hover:text-conflict"
                              title={t.delete}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>

              {/* Local Ollama */}
              <div>
                <div className="mb-2 flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-ink-muted">
                  <Cpu className="h-3.5 w-3.5" />
                  <span>{t.ollamaDiscovered(ollamaModels.length)}</span>
                </div>
                {ollamaModels.length === 0 ? (
                  <div className="rounded-xl border border-line bg-subtle/35 px-3.5 py-3 text-xs text-ink-muted">
                    {t.noOllamaFound}
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {ollamaModels.map((m) => (
                      <div
                        key={m.id}
                        className="flex items-center justify-between gap-2 rounded-xl border border-line bg-surface px-3.5 py-2.5"
                      >
                        <div className="min-w-0">
                          <div className="truncate text-xs font-semibold text-ink">{m.label}</div>
                          <div className="truncate font-mono text-[11px] text-ink-muted">
                            {m.base_url}
                          </div>
                        </div>
                        <div className="flex items-center gap-1">
                          <button
                            type="button"
                            disabled={testingId === m.id}
                            onClick={() => void handleTestSaved(m)}
                            className="rounded-lg border border-line px-2 py-1 text-xs text-ink-secondary hover:text-ink"
                          >
                            {t.testBtn}
                          </button>
                          <button
                            type="button"
                            onClick={() => void handleSetDefault(m)}
                            className="rounded-lg border border-line px-2 py-1 text-xs text-ink-secondary hover:border-accent-border hover:text-accent"
                          >
                            {t.setDefaultBtn}
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Pluggable Enhanced PDF Parser (Builtin / MinerU-Docling HTTP / VLM) */}
              <div className="rounded-xl border border-line bg-subtle/35 p-4 dark:bg-[#141416]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 text-xs font-semibold text-ink">
                    <FileScan className="h-3.5 w-3.5 text-accent" />
                    <span>{locale === "zh" ? "PDF 增强解析引擎（可选）" : "Enhanced PDF Parser (Optional)"}</span>
                  </div>
                  {pdfCfg && (
                    <span className="font-mono text-[10.5px] text-ink-muted">
                      {locale === "zh"
                        ? `本地渲染器：${pdfCfg.pdf_renderer}`
                        : `Renderer: ${pdfCfg.pdf_renderer}`}
                    </span>
                  )}
                </div>
                <p className="mt-1 text-[11.5px] leading-relaxed text-ink-muted">
                  {locale === "zh"
                    ? "默认纯 Go 零依赖解析；遇到双栏学术论文、复杂公式、插图或扫描件 PDF，可挂载 MinerU / Docling 服务或视觉大模型（VLM），并在阅读抽屉「··· → 重新解析」中一键重跑。"
                    : "Defaults to zero-dep Go extraction. For academic PDFs, formulas, diagrams, or scans, attach MinerU/Docling HTTP or a Vision LLM and re-parse from the reader drawer."}
                </p>

                <div className="recessed-track mt-3 inline-flex rounded-[9px] p-[2px] text-[11.5px]">
                  {(
                    [
                      { id: "builtin", zh: "内置纯 Go", en: "Built-in Go" },
                      { id: "mineru", zh: "MinerU / Docling", en: "MinerU / Docling" },
                      { id: "vlm", zh: "视觉模型 VLM", en: "Vision LLM" },
                    ] as const
                  ).map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => {
                        setPdfMode(opt.id);
                        setPdfTestRes(null);
                      }}
                      className={[
                        "rounded-[7px] px-2.5 py-1 font-medium transition",
                        pdfMode === opt.id
                          ? "mode-tab-active"
                          : "text-ink-secondary hover:text-ink",
                      ].join(" ")}
                    >
                      {locale === "zh" ? opt.zh : opt.en}
                    </button>
                  ))}
                </div>

                {pdfMode === "mineru" && (
                  <div className="mt-3 space-y-2.5">
                    <div className="flex flex-wrap gap-1.5">
                      <button
                        type="button"
                        onClick={() => setPdfEndpoint("http://127.0.0.1:8000/file_parse")}
                        className="rounded-md border border-line bg-surface px-2 py-0.5 text-[11px] text-ink-secondary hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8]"
                      >
                        MinerU (8000)
                      </button>
                      <button
                        type="button"
                        onClick={() => setPdfEndpoint("http://127.0.0.1:5001/v1/convert/file")}
                        className="rounded-md border border-line bg-surface px-2 py-0.5 text-[11px] text-ink-secondary hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8]"
                      >
                        Docling-Serve (5001)
                      </button>
                    </div>
                    <input
                      type="text"
                      value={pdfEndpoint}
                      onChange={(e) => setPdfEndpoint(e.target.value)}
                      placeholder="http://127.0.0.1:8000/file_parse"
                      className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                    />
                    <input
                      type="password"
                      value={pdfApiKey}
                      onChange={(e) => setPdfApiKey(e.target.value)}
                      placeholder={
                        pdfCfg?.has_api_key
                          ? locale === "zh"
                            ? "API Key（已加密保存，留空保持不变）"
                            : "API Key (saved, leave blank to keep)"
                          : locale === "zh"
                            ? "可选 API Key / Bearer Token"
                            : "Optional API Key / Bearer Token"
                      }
                      className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                    />
                  </div>
                )}

                {pdfMode === "vlm" && (
                  <div className="mt-3 space-y-2.5">
                    <div className="flex flex-wrap gap-1.5">
                      <button
                        type="button"
                        onClick={() => {
                          setPdfEndpoint("https://api.siliconflow.cn/v1");
                          setPdfModelName("Qwen/Qwen2.5-VL-72B-Instruct");
                        }}
                        className="rounded-md border border-line bg-surface px-2 py-0.5 text-[11px] text-ink-secondary hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8]"
                      >
                        SiliconFlow Qwen2.5-VL
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setPdfEndpoint("https://api.openai.com/v1");
                          setPdfModelName("gpt-4o-mini");
                        }}
                        className="rounded-md border border-line bg-surface px-2 py-0.5 text-[11px] text-ink-secondary hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8]"
                      >
                        OpenAI gpt-4o-mini
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setPdfEndpoint("http://127.0.0.1:11434/v1");
                          setPdfModelName("qwen2.5vl:7b");
                        }}
                        className="rounded-md border border-line bg-surface px-2 py-0.5 text-[11px] text-ink-secondary hover:text-accent dark:bg-[#252529] dark:text-[#D4D4D8]"
                      >
                        Ollama qwen2.5vl
                      </button>
                    </div>
                    <div className="grid gap-2 sm:grid-cols-2">
                      <input
                        type="text"
                        value={pdfEndpoint}
                        onChange={(e) => setPdfEndpoint(e.target.value)}
                        placeholder="https://api.openai.com/v1"
                        className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                      />
                      <input
                        type="text"
                        value={pdfModelName}
                        onChange={(e) => setPdfModelName(e.target.value)}
                        placeholder="gpt-4o-mini / Qwen2.5-VL"
                        className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                      />
                    </div>
                    <div className="grid gap-2 sm:grid-cols-[1fr_110px]">
                      <input
                        type="password"
                        value={pdfApiKey}
                        onChange={(e) => setPdfApiKey(e.target.value)}
                        placeholder={
                          pdfCfg?.has_api_key
                            ? locale === "zh"
                              ? "API Key（已加密保存，留空保持不变）"
                              : "API Key (saved, leave blank to keep)"
                            : "sk-..."
                        }
                        className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                      />
                      <input
                        type="number"
                        min={1}
                        max={40}
                        value={pdfMaxPages}
                        onChange={(e) => setPdfMaxPages(Math.max(1, Math.min(40, Number(e.target.value) || 12)))}
                        title={locale === "zh" ? "单篇最大视觉解析页数" : "Max pages per PDF"}
                        className="w-full rounded-xl border border-line bg-surface px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent dark:bg-[#1C1C20]"
                      />
                    </div>
                  </div>
                )}

                {pdfTestRes && (
                  <div
                    className={[
                      "mt-2.5 rounded-xl border px-3 py-1.5 text-xs",
                      pdfTestRes.ok
                        ? "border-aligned-border bg-aligned-soft text-aligned"
                        : "border-conflict-border bg-conflict-soft text-conflict",
                    ].join(" ")}
                  >
                    {pdfTestRes.message}
                    {pdfTestRes.latency_ms > 0 ? ` (${pdfTestRes.latency_ms}ms)` : ""}
                  </div>
                )}

                <div className="mt-3 flex items-center justify-end gap-2">
                  <button
                    type="button"
                    disabled={pdfTesting}
                    onClick={() => void handleTestPDFParser()}
                    className="inline-flex items-center gap-1 rounded-xl border border-line bg-surface px-3 py-1.5 text-xs font-medium text-ink-secondary hover:text-ink disabled:opacity-50 dark:bg-[#252529] dark:text-[#D4D4D8]"
                  >
                    {pdfTesting ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (
                      <PlugZap className="h-3 w-3 text-accent" />
                    )}
                    <span>{t.testBtn}</span>
                  </button>
                  <button
                    type="button"
                    disabled={pdfSaving}
                    onClick={() => void handleSavePDFParser()}
                    className="rounded-xl bg-accent px-3.5 py-1.5 text-xs font-semibold text-accent-fg hover:bg-accent-hover disabled:opacity-50"
                  >
                    {pdfSaving ? t.saving : t.save}
                  </button>
                </div>
              </div>

              {/* Optional Access Token */}
              <div className="rounded-xl border border-line bg-subtle/35 p-3.5">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-ink">
                  <KeyRound className="h-3.5 w-3.5 text-accent" />
                  <span>{t.accessTokenTitle}</span>
                </div>
                <div className="mt-2 flex gap-2">
                  <input
                    type="password"
                    value={tokenInput}
                    onChange={(e) => setTokenInput(e.target.value)}
                    placeholder={t.accessTokenPlaceholder}
                    className="flex-1 rounded-xl border border-line bg-surface px-3 py-1.5 text-xs text-ink outline-none focus:border-accent"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      setAccessToken(tokenInput);
                      toast(t.toastTokenUpdated, "success");
                      void loadModels();
                      void onModelsUpdated();
                    }}
                    className="rounded-xl border border-line bg-surface px-3.5 py-1.5 text-xs font-semibold text-ink-secondary hover:text-ink"
                  >
                    {t.save}
                  </button>
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
