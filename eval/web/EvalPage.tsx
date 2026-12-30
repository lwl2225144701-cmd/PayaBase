import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  ArrowLeft,
  Check,
  ChevronDown,
  Folder,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  ThumbsDown,
} from "lucide-react";
import { api } from "@/lib/api";
import type { Citation, EvalDataset, EvalRun, KnowledgeBase, ModelView, TraceRecord } from "@/types";
import { BrandLogo } from "@/components/BrandLogo";
import { stripMarkdownSyntax } from "@/lib/snippet";
import { TraceTimeList } from "./TraceTimeList";
import { BenchmarksView } from "./BenchmarksView";
import { DatasetsView } from "./DatasetsView";
import { NewEvalRunModal } from "./NewEvalRunModal";
import { formatCount, formatLatency, formatTraceTime, traceKindLabel, traceLabel } from "./format";

type KindFilter = "" | "ask" | "deliverable";
type EvalTab = "benchmarks" | "traces" | "datasets";

function shortTraceId(id: string): string {
  return id.split("-")[0]?.slice(0, 8) || id.slice(0, 8);
}

function oneLine(text: string): string {
  return (text || "").replace(/\s+/g, " ").trim();
}

export function EvalPage() {
  const [searchParams] = useSearchParams();
  const initialTraceId = searchParams.get("trace") ?? "";
  const tabParam = searchParams.get("tab");
  const initialTab: EvalTab =
    tabParam === "traces" || tabParam === "datasets"
      ? tabParam
      : initialTraceId
        ? "traces"
        : "benchmarks";
  const [activeTab, setActiveTab] = useState<EvalTab>(initialTab);
  const [kbs, setKbs] = useState<KnowledgeBase[]>([]);
  const [selectedKbId, setSelectedKbId] = useState("");
  const [kind, setKind] = useState<KindFilter>("");
  const [search, setSearch] = useState("");
  const [traces, setTraces] = useState<TraceRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reloadTick, setReloadTick] = useState(0);
  const [selectedId, setSelectedId] = useState(initialTraceId);
  const [detail, setDetail] = useState<TraceRecord | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [evalDatasets, setEvalDatasets] = useState<EvalDataset[]>([]);
  const [evalRuns, setEvalRuns] = useState<EvalRun[]>([]);
  const [models, setModels] = useState<ModelView[]>([]);
  const [selectedDatasetId, setSelectedDatasetId] = useState("");
  const [selectedModelId, setSelectedModelId] = useState("");
  const [evalLoading, setEvalLoading] = useState(true);
  const [evalRunning, setEvalRunning] = useState(false);
  const [evalError, setEvalError] = useState("");
  const [evalReloadTick] = useState(0);
  const [runModalOpen, setRunModalOpen] = useState(false);

  useEffect(() => {
    let alive = true;
    api
      .listKBs()
      .then((res) => {
        if (alive) setKbs(res);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError("");
    api
      .listTraces({ kind: kind || undefined, kb_id: selectedKbId || undefined, limit: 100 })
      .then((res) => {
        if (!alive) return;
        setTraces(res.traces);
        setLoading(false);
        setSelectedId((prev) => {
          if (prev && res.traces.some((t) => t.id === prev)) return prev;
          if (initialTraceId && res.traces.some((t) => t.id === initialTraceId)) return initialTraceId;
          return res.traces[0]?.id ?? "";
        });
      })
      .catch((err) => {
        if (!alive) return;
        setTraces([]);
        setError(err instanceof Error ? err.message : "读取调用记录失败");
        setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [kind, selectedKbId, reloadTick]); // initialTraceId is an initial selection hint.

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setDetailError("");
      return;
    }
    let alive = true;
    setDetailLoading(true);
    setDetailError("");
    api
      .getTrace(selectedId)
      .then((res) => {
        if (!alive) return;
        setDetail(res);
        setDetailLoading(false);
      })
      .catch((err) => {
        if (!alive) return;
        setDetail(null);
        setDetailError(err instanceof Error ? err.message : "读取记录详情失败");
        setDetailLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [selectedId, reloadTick]);

  const visibleTraces = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return traces;
    return traces.filter((t) =>
      `${traceLabel(t)} ${t.model_label} ${t.label} ${t.kind}`.toLowerCase().includes(q)
    );
  }, [traces, search]);

  useEffect(() => {
    let alive = true;
    setEvalLoading(true);
    setEvalError("");
    Promise.all([api.listEvalDatasets(), api.listEvalRuns({ limit: 50 }), api.listModels()])
      .then(([ds, rs, ms]) => {
        if (!alive) return;
        setEvalDatasets(ds.datasets);
        setEvalRuns(rs.runs);
        setModels(ms);
        const firstDataset = ds.datasets[0]?.id ?? "";
        setSelectedDatasetId((prev) => prev || firstDataset);
        setSelectedModelId((prev) => prev || ms.find((m) => m.is_default)?.id || ms[0]?.id || "");
        setEvalLoading(false);
      })
      .catch((err) => {
        if (!alive) return;
        setEvalError(err instanceof Error ? err.message : "读取评测数据失败");
        setEvalLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [evalReloadTick]);

  const startEvalRun = async (args: {
    datasetId: string;
    modelId: string;
    level: "full" | "fts_only";
  }) => {
    if (evalRunning || !args.datasetId) return;
    setRunModalOpen(false);
    setEvalRunning(true);
    setEvalError("");
    setActiveTab("benchmarks");
    try {
      const modelLabel = models.find((m) => m.id === args.modelId)?.label;
      const run = await api.createEvalRun({
        dataset_id: args.datasetId,
        model_id: args.modelId,
        model_label: modelLabel,
        level: args.level,
      });
      setEvalRuns((prev) => [run, ...prev.filter((r) => r.id !== run.id)]);
      setSelectedDatasetId(args.datasetId);
      if (args.modelId) setSelectedModelId(args.modelId);
    } catch (err) {
      setEvalError(err instanceof Error ? err.message : "评测运行失败");
    } finally {
      setEvalRunning(false);
    }
  };

  const filters: { value: KindFilter; label: string }[] = [
    { value: "", label: "All" },
    { value: "ask", label: "Ask" },
    { value: "deliverable", label: "Deliverable" },
  ];

  return (
    <div className="min-h-screen bg-canvas text-ink">
      {/* Screenshot-style top navigation. M2/M3 entries are deliberately disabled. */}
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-[1440px] flex-wrap items-center gap-2.5 px-4 py-3 md:px-6">
          <Link to="/" className="inline-flex shrink-0 items-center gap-2.5 text-ink">
            <BrandLogo className="h-7 w-7" />
            <span className="text-base font-bold tracking-tight">PayaBase</span>
          </Link>
          <Link
            to="/"
            className="inline-flex shrink-0 items-center gap-1.5 rounded-xl border border-line bg-surface px-2.5 py-1.5 text-[12px] font-semibold text-ink-secondary transition hover:border-line-strong hover:text-ink"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            Workspace
          </Link>
          {activeTab === "traces" && (
          <div className="relative shrink-0">
            <Folder className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
            <select
              aria-label="按知识库筛选调用记录"
              value={selectedKbId}
              onChange={(e) => setSelectedKbId(e.target.value)}
              className="max-w-[210px] appearance-none rounded-xl border border-line bg-surface py-1.5 pl-7 pr-7 text-[12px] font-semibold text-ink outline-none transition hover:border-line-strong focus:border-accent-border"
            >
              <option value="">全部知识库</option>
              {kbs.map((kb) => (
                <option key={kb.id} value={kb.id}>
                  {kb.name}
                </option>
              ))}
            </select>
            <ChevronDown className="pointer-events-none absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
          </div>
          )}

          <nav
            aria-label="评测阶段入口"
            className="order-last mx-auto inline-flex w-full items-center justify-center gap-1 rounded-2xl border border-line bg-subtle/70 p-1 sm:order-none sm:w-auto"
          >
            {(
              [
                ["benchmarks", "Benchmarks"],
                ["traces", "Traces"],
                ["datasets", "Datasets"],
              ] as [EvalTab, string][]
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                aria-pressed={activeTab === id}
                onClick={() => setActiveTab(id)}
                className={`rounded-xl px-4 py-1.5 text-xs font-semibold transition ${
                  activeTab === id
                    ? "bg-surface text-accent shadow-2xs"
                    : "text-ink-secondary hover:text-ink"
                }`}
              >
                {label}
              </button>
            ))}
          </nav>

          <button
            type="button"
            onClick={() => setRunModalOpen(true)}
            disabled={evalRunning || !selectedDatasetId}
            title={
              evalRunning
                ? "正在运行评测"
                : !selectedDatasetId
                  ? "还没有评测题库"
                  : "选择模型和评测层级后开始评测"
            }
            className="ml-auto inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-55"
          >
            {evalRunning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" />}
            {evalRunning ? "Running..." : "Run Eval"}
          </button>
        </div>
      </header>

      <main className="mx-auto max-w-[1440px] px-4 py-5 md:px-6">
        {activeTab === "traces" && (
          <>
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex items-center gap-1 rounded-2xl border border-line bg-surface p-1 shadow-2xs">
            {filters.map((f) => (
              <button
                key={f.value}
                type="button"
                aria-pressed={kind === f.value}
                onClick={() => setKind(f.value)}
                className={`rounded-xl px-4 py-1.5 text-xs font-semibold transition ${
                  kind === f.value
                    ? "bg-accent-soft text-accent"
                    : "text-ink-secondary hover:bg-subtle hover:text-ink"
                }`}
              >
                {f.label}
              </button>
            ))}
          </div>
          <button
            type="button"
            disabled
            title="点踩与错题反哺将在 M3 开放"
            className="inline-flex cursor-not-allowed items-center gap-1.5 rounded-2xl border border-line bg-surface px-3.5 py-2 text-xs font-semibold text-ink-muted opacity-65"
          >
            <ThumbsDown className="h-3.5 w-3.5 text-[#D99A2B]" />
            仅看踩过的回答
          </button>

          <div className="relative ml-auto w-full sm:w-72">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter traces..."
              aria-label="搜索调用记录"
              className="w-full rounded-2xl border border-line bg-surface py-2 pl-9 pr-3 text-xs text-ink outline-none transition placeholder:text-ink-muted hover:border-line-strong focus:border-accent-border"
            />
          </div>
        </div>

        <div className="mt-4 grid min-h-[660px] overflow-hidden rounded-2xl border border-line bg-surface shadow-panel lg:grid-cols-[minmax(280px,340px)_1fr]">
          <aside className="border-b border-line lg:border-b-0 lg:border-r">
            <div className="flex items-center justify-between px-4 pb-2.5 pt-4">
              <span className="text-[11px] font-semibold uppercase tracking-[0.12em] text-ink-secondary">
                Recent Calls ({visibleTraces.length})
              </span>
              <span className="font-mono text-[10.5px] uppercase tracking-[0.08em] text-ink-muted">
                SQLite WAL
              </span>
            </div>

            {loading && traces.length === 0 ? (
              <div className="flex items-center justify-center gap-2 px-4 py-16 text-xs text-ink-muted">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                正在读取调用记录…
              </div>
            ) : error ? (
              <div className="mx-4 rounded-xl border border-conflict-border bg-conflict-soft px-3 py-3 text-xs text-conflict">
                <div className="font-semibold">读取失败</div>
                <div className="mt-1 leading-relaxed">{error}</div>
                <button
                  type="button"
                  onClick={() => setReloadTick((v) => v + 1)}
                  className="mt-2 rounded-lg bg-surface px-2.5 py-1 font-semibold text-ink"
                >
                  重试
                </button>
              </div>
            ) : visibleTraces.length === 0 ? (
              <div className="px-5 py-16 text-center">
                <p className="text-xs leading-relaxed text-ink-muted">
                  {traces.length > 0 ? "没有匹配的记录，换个关键词试试。" : "还没有调用记录。" }
                  {traces.length === 0 && (
                    <>
                      <br />
                      去工作台问一个问题试试。
                    </>
                  )}
                </p>
                {traces.length === 0 && (
                  <Link
                    to="/"
                    className="mt-3 inline-flex items-center gap-1 rounded-lg bg-accent px-3 py-1.5 text-xs font-semibold text-accent-fg"
                  >
                    去工作台
                  </Link>
                )}
              </div>
            ) : (
              <div className="scrollbar-thin max-h-[calc(100vh-220px)] overflow-y-auto">
                {visibleTraces.map((t) => (
                  <TraceListItem
                    key={t.id}
                    trace={t}
                    active={selectedId === t.id}
                    onSelect={() => setSelectedId(t.id)}
                  />
                ))}
              </div>
            )}
          </aside>

          <section className="min-w-0 p-4 md:p-6">
            {detailLoading ? (
              <div className="flex min-h-[520px] items-center justify-center gap-2 text-xs text-ink-muted">
                <Loader2 className="h-4 w-4 animate-spin" />
                正在读取记录详情…
              </div>
            ) : detailError ? (
              <div className="rounded-xl border border-conflict-border bg-conflict-soft px-4 py-3 text-xs text-conflict">
                <div className="font-semibold">读取详情失败</div>
                <p className="mt-1">{detailError}</p>
              </div>
            ) : !detail ? (
              <div className="flex min-h-[520px] flex-col items-center justify-center text-center">
                <div className="mb-2 text-sm font-semibold text-ink-secondary">选择一条调用记录</div>
                <p className="max-w-xs text-xs leading-relaxed text-ink-muted">
                  左侧点开任意问答或成品生成记录，这里会显示它的耗时、Token 和引用核验结果。
                </p>
              </div>
            ) : (
              <TraceDetail trace={detail} onRefresh={() => setReloadTick((v) => v + 1)} />
            )}
          </section>
        </div>
          </>
        )}
        {activeTab === "benchmarks" && (
          <BenchmarksView
            datasets={evalDatasets}
            runs={evalRuns}
            models={models}
            selectedDatasetId={selectedDatasetId}
            selectedModelId={selectedModelId}
            loading={evalLoading}
            running={evalRunning}
            error={evalError}
            onSelectDataset={setSelectedDatasetId}
            onSelectModel={setSelectedModelId}
            onRunEval={() => setRunModalOpen(true)}
            onOpenDatasets={() => setActiveTab("datasets")}
          />
        )}
        {activeTab === "datasets" && (
          <DatasetsView
            datasets={evalDatasets}
            selectedDatasetId={selectedDatasetId}
            loading={evalLoading}
            onSelectDataset={setSelectedDatasetId}
          />
        )}
      </main>
      <NewEvalRunModal
        open={runModalOpen}
        datasets={evalDatasets}
        models={models}
        initialDatasetId={selectedDatasetId}
        initialModelId={selectedModelId}
        running={evalRunning}
        onClose={() => setRunModalOpen(false)}
        onStart={(args) => void startEvalRun(args)}
      />
    </div>
  );
}

function TraceListItem({
  trace,
  active,
  onSelect,
}: {
  trace: TraceRecord;
  active: boolean;
  onSelect: () => void;
}) {
  const isAsk = trace.kind === "ask";
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-current={active ? "true" : undefined}
      className={`relative block w-full border-b border-line/70 px-4 py-3.5 text-left transition ${
        active ? "bg-accent-soft/55" : "hover:bg-subtle/55"
      }`}
    >
      {active && <span className="absolute inset-y-0 left-0 w-[3px] bg-accent" />}
      <div className="flex items-center gap-2">
        <span
          className={`inline-flex shrink-0 items-center rounded-md px-1.5 py-0.5 text-[10px] font-semibold ${
            isAsk ? "bg-accent-soft text-accent" : "bg-gap-soft text-gap"
          }`}
        >
          {isAsk ? "Ask" : "Deliverable"}
        </span>
        <span className="truncate text-sm font-semibold text-ink">{traceLabel(trace)}</span>
      </div>
      <div className="mt-1.5 flex flex-wrap items-center gap-x-1.5 text-[11px] text-ink-muted">
        <span className="max-w-[140px] truncate">{trace.model_label || "未知模型"}</span>
        <span>·</span>
        <span className="font-mono text-ink-secondary">{formatLatency(trace.total_ms)}</span>
        <span>·</span>
        <span className="font-mono text-ink-secondary">
          {trace.usage_reported ? `${formatCount(trace.total_tokens)} tok` : "Token 未上报"}
        </span>
      </div>
      {trace.status !== "ok" && (
        <div className="mt-1 text-[10.5px] font-medium text-conflict">
          {trace.status === "canceled" ? "已取消" : "失败"}
        </div>
      )}
    </button>
  );
}

function TraceDetail({ trace, onRefresh }: { trace: TraceRecord; onRefresh: () => void }) {
  const ok = trace.status === "ok";
  const evidence = trace.evidence ?? [];
  const citations = trace.citations ?? [];
  const ftsSpan = trace.spans?.find((s) => s.key === "fts");
  const citeSpan = trace.spans?.find((s) => s.key === "cite_check");
  const ftsUsed = ftsSpan?.status === "ok";
  const totalCited = citations.length + (trace.hallucinated_citation_count ?? 0);
  const groundedPct = totalCited > 0 ? Math.round((citations.length / totalCited) * 100) : null;
  const tokenLine = trace.usage_reported
    ? `In ${formatCount(trace.input_tokens)} / Out ${formatCount(trace.output_tokens)} tok`
    : "Token 未上报";

  return (
    <div>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="font-mono text-xs text-ink-secondary">Trace #{shortTraceId(trace.id)}</span>
          <span className="rounded-md bg-accent-soft px-1.5 py-0.5 text-[10px] font-semibold text-accent">
            {traceKindLabel(trace.kind)}
          </span>
          <span className="text-xs text-ink-secondary">
            {trace.model_label || "未知模型"}{" "}
            <span className="font-mono text-ink-muted">{tokenLine}</span>
          </span>
        </div>
        <button
          type="button"
          disabled
          title="题库功能将在 M2/M3 开放"
          className="inline-flex shrink-0 cursor-not-allowed items-center gap-1.5 rounded-xl bg-accent/55 px-3.5 py-1.5 text-[11px] font-semibold text-accent-fg opacity-70"
        >
          <Plus className="h-3.5 w-3.5" />
          Convert to Eval Case
        </button>
      </div>

      <h1 className="mt-2 break-words text-[22px] font-bold leading-snug tracking-tight text-ink">
        {traceLabel(trace)}
      </h1>
      <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-ink-muted">
        <span className={ok ? "text-aligned" : "text-conflict"}>
          {ok ? "成功" : trace.status === "canceled" ? "已取消" : "失败"}
        </span>
        <span>·</span>
        <span>{formatTraceTime(trace.created_at)}</span>
        <span>·</span>
        <span>总耗时 {formatLatency(trace.total_ms)}</span>
        {trace.tool_rounds > 0 && (
          <>
            <span>·</span>
            <span>{trace.tool_rounds} 轮工具调用</span>
          </>
        )}
        <button
          type="button"
          onClick={onRefresh}
          title="刷新记录"
          aria-label="刷新记录"
          className="ml-1 inline-flex items-center rounded-md p-1 text-ink-muted hover:bg-subtle hover:text-ink"
        >
          <RefreshCw className="h-3 w-3" />
        </button>
      </div>

      <div className="mt-4">
        <TraceTimeList trace={trace} />
      </div>

      <div className="mt-4 rounded-2xl border border-line bg-surface p-4">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-sm font-semibold text-ink">
            {ftsUsed ? `FTS5 Retrieval (${evidence.length} hits)` : `Fast Path 证据 (${evidence.length} 段)`}
          </h2>
          <span className="shrink-0 font-mono text-xs text-ink-secondary">
            {ftsUsed ? `${ftsSpan?.duration_ms ?? 0}ms` : "跳过"}
          </span>
        </div>
        {evidence.length === 0 ? (
          <div className="mt-3 rounded-lg bg-subtle/45 px-3 py-3 text-xs text-ink-muted">
            这条记录没有保存证据明细。
          </div>
        ) : (
          <div className="mt-3 max-h-64 space-y-1.5 overflow-y-auto pr-1">
            {evidence.map((c) => (
              <EvidenceRow key={c.marker} citation={c} />
            ))}
          </div>
        )}
      </div>

      <div className="mt-4 rounded-2xl border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-ink">Citation Verification</h2>
          <span className="shrink-0 font-mono text-xs text-ink-secondary">
            {citeSpan?.duration_ms ?? 0}ms ·{" "}
            <span className={groundedPct === 100 || groundedPct === null ? "text-aligned" : "text-[#B78103]"}>
              {groundedPct === null ? "无引用" : `${groundedPct}% Grounded`}
            </span>
          </span>
        </div>
        <div className="mt-3 space-y-2">
          {citations.map((c) => (
            <div key={c.marker} className="flex items-start gap-2 text-xs leading-relaxed">
              <Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-aligned" />
              <span className="min-w-0 text-ink-secondary">
                <span className="font-mono font-semibold text-ink">[{c.marker}]</span>{" "}
                Matched {c.doc_title} §{c.section_no} (L{c.start_line}–{c.end_line}):{" "}
                <span className="text-ink-muted">{oneLine(stripMarkdownSyntax(c.snippet))}</span>
              </span>
            </div>
          ))}
          {citations.length === 0 && (
            <div className="text-xs text-ink-muted">这条记录里没有有效的 [Sn] 引用。</div>
          )}
          {(trace.hallucinated_citation_count ?? 0) > 0 && (
            <div className="rounded-lg border border-conflict-border bg-conflict-soft px-3 py-2 text-xs text-conflict">
              已过滤 {trace.hallucinated_citation_count} 个未注册引用编号。
            </div>
          )}
        </div>
      </div>

      {trace.error_message && (
        <div className="mt-4 rounded-xl border border-conflict-border bg-conflict-soft px-3.5 py-2.5 text-xs leading-relaxed text-conflict">
          <div className="font-semibold">错误信息</div>
          <div className="mt-1 break-words">{trace.error_message}</div>
        </div>
      )}
    </div>
  );
}

function EvidenceRow({ citation }: { citation: Citation }) {
  return (
    <div className="flex items-start gap-2 rounded-lg bg-subtle/45 px-2.5 py-2 text-xs leading-relaxed">
      <span className="shrink-0 rounded-md bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] font-semibold text-accent">
        [{citation.marker}]
      </span>
      <span className="min-w-0">
        <span className="font-medium text-ink">{citation.doc_title}</span>
        <span className="ml-1 text-ink-muted">§{citation.section_no}</span>
        <span className="ml-2 text-ink-secondary">{oneLine(stripMarkdownSyntax(citation.snippet))}</span>
      </span>
    </div>
  );
}
