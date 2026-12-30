import { useEffect, useState } from "react";
import { CirclePlay, Loader2, Play, X } from "lucide-react";
import type { EvalDataset, ModelView } from "@/types";

interface NewEvalRunModalProps {
  open: boolean;
  datasets: EvalDataset[];
  models: ModelView[];
  initialDatasetId: string;
  initialModelId: string;
  running: boolean;
  onClose: () => void;
  onStart: (args: { datasetId: string; modelId: string; level: "full" | "fts_only" }) => void;
}

export function NewEvalRunModal({
  open,
  datasets,
  models,
  initialDatasetId,
  initialModelId,
  running,
  onClose,
  onStart,
}: NewEvalRunModalProps) {
  const [datasetId, setDatasetId] = useState(initialDatasetId);
  const [modelId, setModelId] = useState(initialModelId);
  const [level, setLevel] = useState<"full" | "fts_only">("full");

  useEffect(() => {
    if (!open) return;
    setDatasetId(initialDatasetId || datasets[0]?.id || "");
    setModelId(initialModelId || models.find((m) => m.is_default)?.id || models[0]?.id || "");
    setLevel("full");
  }, [open, initialDatasetId, initialModelId, datasets, models]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !running) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, running, onClose]);

  if (!open) return null;
  const canStart = !!datasetId && (level === "fts_only" || !!modelId) && !running;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-[rgba(16,24,40,0.36)] p-4 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="new-eval-run-title"
      onClick={(e) => {
        if (e.target === e.currentTarget && !running) onClose();
      }}
    >
      <div className="w-full max-w-[660px] rounded-2xl border border-line bg-surface p-5 shadow-panel md:p-6">
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2">
            <CirclePlay className="h-5 w-5 text-accent" />
            <h2 id="new-eval-run-title" className="text-base font-bold tracking-tight text-ink">
              新建评测实验（Eval Run）
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={running}
            aria-label="关闭新建评测实验"
            className="rounded-lg p-1 text-ink-muted transition hover:bg-subtle hover:text-ink disabled:opacity-50"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="mt-5">
          <label className="text-xs font-semibold text-ink" htmlFor="eval-modal-dataset">
            评测题库（Dataset）
          </label>
          <select
            id="eval-modal-dataset"
            value={datasetId}
            onChange={(e) => setDatasetId(e.target.value)}
            className="mt-1.5 w-full rounded-xl border border-line bg-subtle/45 px-3 py-2.5 text-xs font-medium text-ink outline-none focus:border-accent-border"
          >
            {datasets.length === 0 && <option value="">暂无评测题库</option>}
            {datasets.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}（{d.cases.length} cases）
              </option>
            ))}
          </select>
        </div>

        <div className="mt-4 grid gap-3 sm:grid-cols-2">
          <label className="block text-xs font-semibold text-ink" htmlFor="eval-modal-model-a">
            Model A（主测）
            <select
              id="eval-modal-model-a"
              value={modelId}
              onChange={(e) => setModelId(e.target.value)}
              className="mt-1.5 w-full rounded-xl border border-line bg-subtle/45 px-3 py-2.5 text-xs font-medium text-ink outline-none focus:border-accent-border"
            >
              {models.length === 0 && <option value="">未配置模型</option>}
              {models.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label}
                </option>
              ))}
            </select>
          </label>

          <label
            className="block cursor-not-allowed text-xs font-semibold text-ink-muted"
            htmlFor="eval-modal-model-b"
            title="双模型对比视图将在后续版本开放"
          >
            Model B（对照 PK）
            <select
              id="eval-modal-model-b"
              disabled
              value=""
              className="mt-1.5 w-full cursor-not-allowed rounded-xl border border-line bg-subtle/35 px-3 py-2.5 text-xs font-medium text-ink-muted opacity-70"
            >
              <option value="">暂不启用（对比视图待开放）</option>
            </select>
          </label>
        </div>

        <div className="mt-5">
          <div className="text-xs font-semibold text-ink">评测层级</div>
          <div className="mt-1.5 grid gap-2 sm:grid-cols-2">
            <button
              type="button"
              role="radio"
              aria-checked={level === "full"}
              onClick={() => setLevel("full")}
              className={`rounded-xl border px-3 py-3 text-left transition ${
                level === "full"
                  ? "border-accent-border bg-accent-soft/60 ring-1 ring-accent-border"
                  : "border-line bg-surface hover:border-line-strong"
              }`}
            >
              <div className="flex items-center gap-2 text-xs font-semibold text-ink">
                <span
                  className={`flex h-3.5 w-3.5 items-center justify-center rounded-full border ${
                    level === "full" ? "border-accent" : "border-line-strong"
                  }`}
                >
                  {level === "full" && <span className="h-1.5 w-1.5 rounded-full bg-accent" />}
                </span>
                L1 + L2 全链路
              </div>
              <div className="mt-1 pl-5 text-[11px] text-ink-muted">FTS5 + Agent E2E</div>
            </button>
            <button
              type="button"
              role="radio"
              aria-checked={level === "fts_only"}
              onClick={() => setLevel("fts_only")}
              className={`rounded-xl border px-3 py-3 text-left transition ${
                level === "fts_only"
                  ? "border-accent-border bg-accent-soft/60 ring-1 ring-accent-border"
                  : "border-line bg-surface hover:border-line-strong"
              }`}
            >
              <div className="flex items-center gap-2 text-xs font-semibold text-ink">
                <span
                  className={`flex h-3.5 w-3.5 items-center justify-center rounded-full border ${
                    level === "fts_only" ? "border-accent" : "border-line-strong"
                  }`}
                >
                  {level === "fts_only" && <span className="h-1.5 w-1.5 rounded-full bg-accent" />}
                </span>
                仅 L1 FTS5 检索
              </div>
              <div className="mt-1 pl-5 text-[11px] text-ink-muted">零 Token · 毫秒级</div>
            </button>
          </div>
        </div>

        <div className="mt-6 flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            disabled={running}
            className="rounded-xl px-3.5 py-2 text-xs font-semibold text-ink-secondary transition hover:bg-subtle disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            disabled={!canStart}
            onClick={() => onStart({ datasetId, modelId: level === "fts_only" ? "" : modelId, level })}
            className="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-55"
          >
            {running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
            {running ? "正在评测..." : "开始评测"}
          </button>
        </div>
      </div>
    </div>
  );
}
