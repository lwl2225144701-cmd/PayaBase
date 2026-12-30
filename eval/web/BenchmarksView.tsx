import { useEffect, useMemo, useState } from "react";
import {
  Activity,
  Check,
  ChevronDown,
  Database,
  Loader2,
  Play,
  Search,
  X,
} from "lucide-react";
import type { EvalCaseItem, EvalDataset, EvalRun, ModelView, TraceRecord } from "@/types";
import { TraceTimeList } from "./TraceTimeList";
import { formatCount, formatLatency, formatTraceTime } from "./format";

interface BenchmarksViewProps {
  datasets: EvalDataset[];
  runs: EvalRun[];
  models: ModelView[];
  selectedDatasetId: string;
  selectedModelId: string;
  loading: boolean;
  running: boolean;
  error: string;
  onSelectDataset: (id: string) => void;
  onSelectModel: (id: string) => void;
  onRunEval: () => void;
  onOpenDatasets: () => void;
}

type CaseFilter = "all" | "failed" | "passed" | "trap";

function runShortId(id: string): string {
  return id.split("-")[0]?.slice(0, 6) || id.slice(0, 6);
}

export function BenchmarksView({
  datasets,
  runs,
  models,
  selectedDatasetId,
  selectedModelId,
  loading,
  running,
  error,
  onSelectDataset,
  onSelectModel,
  onRunEval,
  onOpenDatasets,
}: BenchmarksViewProps) {
  const [caseFilter, setCaseFilter] = useState<CaseFilter>("all");
  const [caseSearch, setCaseSearch] = useState("");
  const [selectedCaseId, setSelectedCaseId] = useState("");

  const dataset = datasets.find((d) => d.id === selectedDatasetId) ?? datasets[0] ?? null;
  const datasetRuns = useMemo(
    () => runs.filter((r) => !dataset || r.dataset_id === dataset.id),
    [runs, dataset]
  );
  const run = datasetRuns[0] ?? null;

  useEffect(() => {
    if (!run) {
      setSelectedCaseId("");
      return;
    }
    setSelectedCaseId((prev) => {
      if (prev && run.items.some((i) => i.id === prev)) return prev;
      return run.items.find((i) => i.status === "FAIL")?.id ?? run.items[0]?.id ?? "";
    });
  }, [run?.id]); // run identity is enough to reset the selected case.

  useEffect(() => {
    setCaseFilter("all");
    setCaseSearch("");
  }, [dataset?.id, run?.id]);

  const filteredItems = useMemo(() => {
    if (!run) return [];
    const q = caseSearch.trim().toLowerCase();
    return run.items.filter((it) => {
      if (caseFilter === "failed" && it.status !== "FAIL") return false;
      if (caseFilter === "passed" && it.status !== "PASS") return false;
      if (caseFilter === "trap" && it.type !== "Trap") return false;
      if (!q) return true;
      return `${it.code} ${it.title} ${it.question} ${it.type}`.toLowerCase().includes(q);
    });
  }, [run, caseFilter, caseSearch]);

  const selectedItem = run?.items.find((it) => it.id === selectedCaseId) ?? null;
  const runningLabel = running ? "正在评测..." : "Run Eval";
  const canRun = !!dataset && !!selectedModelId && !running;

  if (loading && datasets.length === 0) {
    return (
      <div className="flex min-h-[520px] items-center justify-center gap-2 text-xs text-ink-muted">
        <Loader2 className="h-4 w-4 animate-spin" />
        正在读取评测题库与运行结果…
      </div>
    );
  }

  if (datasets.length === 0) {
    return (
      <div className="flex min-h-[520px] flex-col items-center justify-center rounded-2xl border border-line bg-surface text-center shadow-panel">
        <Database className="mb-2 h-6 w-6 text-ink-muted" />
        <div className="text-sm font-semibold text-ink-secondary">还没有评测题库</div>
        <p className="mt-1 max-w-sm text-xs leading-relaxed text-ink-muted">
          到 Datasets 查看题库结构，或先准备一个包含题目、期望章节和必含事实的题库。
        </p>
        <button
          type="button"
          onClick={onOpenDatasets}
          className="mt-3 rounded-lg bg-accent px-3 py-1.5 text-xs font-semibold text-accent-fg"
        >
          打开 Datasets
        </button>
      </div>
    );
  }

  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        <label className="inline-flex items-center gap-1.5 rounded-2xl border border-line bg-surface px-3 py-2 text-xs font-semibold text-ink-secondary shadow-2xs">
          <Database className="h-3.5 w-3.5 text-accent" />
          <span>Dataset:</span>
          <select
            value={dataset?.id ?? ""}
            onChange={(e) => onSelectDataset(e.target.value)}
            className="max-w-[210px] appearance-none bg-transparent text-xs font-semibold text-ink outline-none"
            aria-label="选择评测题库"
          >
            {datasets.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </select>
          <ChevronDown className="h-3 w-3 text-ink-muted" />
        </label>

        <label className="inline-flex items-center gap-1.5 rounded-2xl border border-line bg-surface px-3 py-2 text-xs font-semibold text-ink-secondary shadow-2xs">
          <span>Model:</span>
          <select
            value={selectedModelId}
            onChange={(e) => onSelectModel(e.target.value)}
            className="max-w-[190px] appearance-none bg-transparent text-xs font-semibold text-ink outline-none"
            aria-label="选择评测模型"
          >
            {models.length === 0 && <option value="">未配置模型</option>}
            {models.map((m) => (
              <option key={m.id} value={m.id}>
                {m.label}
              </option>
            ))}
          </select>
          <ChevronDown className="h-3 w-3 text-ink-muted" />
        </label>

        <label
          title="Compare Model 将在后续版本开放"
          className="inline-flex cursor-not-allowed items-center gap-2 rounded-2xl border border-line bg-surface px-3 py-2 text-xs font-semibold text-ink-muted opacity-60"
        >
          <span className="relative inline-flex h-4 w-7 items-center rounded-full bg-subtle">
            <span className="absolute left-0.5 h-3 w-3 rounded-full bg-surface shadow-2xs" />
          </span>
          Compare Model
        </label>

        <button
          type="button"
          disabled={!canRun}
          onClick={onRunEval}
          title={running ? "正在运行评测" : !selectedModelId ? "请先选择模型" : "对当前题库运行一次评测"}
          className="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-55"
        >
          {running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
          {runningLabel}
        </button>

        <span className="ml-auto inline-flex items-center gap-2 text-[11px] text-ink-muted">
          {run ? (
            <>
              <Check className="h-3.5 w-3.5 text-aligned" />
              <span className="rounded-full border border-aligned-border bg-aligned-soft px-2 py-0.5 font-semibold text-aligned">
                Completed · {run.items.length}/{dataset?.cases.length ?? run.items.length}
              </span>
              <span className="font-mono">
                Run #{runShortId(run.id)} · {formatTraceTime(run.created_at)} · {run.items.length} Cases
              </span>
            </>
          ) : (
            <span>还没有评测运行</span>
          )}
        </span>
      </div>

      {error && (
        <div className="mt-3 rounded-xl border border-conflict-border bg-conflict-soft px-3 py-2 text-xs text-conflict">
          {error}
        </div>
      )}

      {!run ? (
        <div className="mt-4 flex min-h-[420px] flex-col items-center justify-center rounded-2xl border border-line bg-surface text-center shadow-panel">
          <Activity className="mb-2 h-6 w-6 text-ink-muted" />
          <div className="text-sm font-semibold text-ink-secondary">还没有评测运行</div>
          <p className="mt-1 max-w-sm text-xs leading-relaxed text-ink-muted">
            选择上方题库与模型，点击 Run Eval；完成后这里会出现通过率、引用正确率、事实覆盖率和检索命中率。
          </p>
        </div>
      ) : (
        <>
          <div className="mt-4 grid grid-cols-4 gap-3">
            <KpiCard
              label="Overall Pass Rate"
              value={`${run.metrics.pass_rate.toFixed(1)}%`}
              sub={`${run.metrics.passed_n}/${run.metrics.total_n} passed`}
              badge="单模型"
              badgeClass="bg-aligned-soft text-aligned"
            />
            <KpiCard
              label="Citation Groundedness"
              value={`${run.metrics.grounded.toFixed(1)}%`}
              sub={`${run.metrics.blocked_n} hallucinated blocked`}
              badge={run.metrics.blocked_n > 0 ? `${run.metrics.blocked_n} blocked` : "0 blocked"}
              badgeClass={run.metrics.blocked_n > 0 ? "bg-conflict-soft text-conflict" : "bg-aligned-soft text-aligned"}
            />
            <KpiCard
              label="Fact Coverage"
              value={`${run.metrics.fact_coverage.toFixed(1)}%`}
              sub={`${run.metrics.missed_facts_n} missed facts`}
              badge="Required Facts"
              badgeClass="bg-subtle text-ink-secondary"
            />
            <KpiCard
              label="FTS5 HitRate@5"
              value={`${run.metrics.hit_rate.toFixed(1)}% · ${run.metrics.fts_ms}ms`}
              sub={`P95 ${run.metrics.p95_ms}ms · Layer 1`}
              badge="SQLite FTS5"
              badgeClass="bg-accent-soft text-accent"
            />
          </div>

          <div className="mt-4 grid min-h-[620px] overflow-hidden rounded-2xl border border-line bg-surface shadow-panel lg:grid-cols-[minmax(280px,330px)_1fr]">
            <aside className="border-b border-line lg:border-b-0 lg:border-r">
              <div className="px-4 pb-2 pt-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-[11px] font-bold uppercase tracking-[0.12em] text-ink-secondary">
                    TEST CASES ({filteredItems.length})
                  </span>
                  <div className="flex flex-wrap items-center gap-1">
                    {(
                      [
                        ["all", "All"],
                        ["failed", "Failed"],
                        ["passed", "Passed"],
                        ["trap", "Trap"],
                      ] as [CaseFilter, string][]
                    ).map(([value, label]) => (
                      <button
                        key={value}
                        type="button"
                        aria-pressed={caseFilter === value}
                        onClick={() => setCaseFilter(value)}
                        className={`rounded-lg px-2 py-1 text-[11px] font-semibold transition ${
                          caseFilter === value
                            ? "bg-accent-soft text-accent"
                            : "text-ink-muted hover:bg-subtle hover:text-ink"
                        }`}
                      >
                        {label}
                      </button>
                    ))}
                  </div>
                </div>
                <div className="relative mt-3">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
                  <input
                    type="search"
                    value={caseSearch}
                    onChange={(e) => setCaseSearch(e.target.value)}
                    placeholder="搜索用例..."
                    aria-label="搜索评测用例"
                    className="w-full rounded-xl border border-transparent bg-subtle/60 py-2 pl-8 pr-3 text-xs text-ink outline-none placeholder:text-ink-muted focus:border-accent-border focus:bg-surface"
                  />
                </div>
              </div>

              <div className="scrollbar-thin max-h-[640px] overflow-y-auto">
                {filteredItems.length === 0 ? (
                  <div className="px-4 py-10 text-center text-xs text-ink-muted">没有匹配的用例。</div>
                ) : (
                  filteredItems.map((it) => (
                    <CaseRow
                      key={it.id}
                      item={it}
                      active={selectedItem?.id === it.id}
                      onSelect={() => setSelectedCaseId(it.id)}
                    />
                  ))
                )}
              </div>
            </aside>

            <section className="min-w-0 p-4 md:p-6">
              {selectedItem && run ? (
                <CaseDetail item={selectedItem} run={run} />
              ) : (
                <div className="flex min-h-[420px] items-center justify-center text-xs text-ink-muted">
                  左侧选择一道评测用例查看结果。
                </div>
              )}
            </section>
          </div>
        </>
      )}
    </div>
  );
}

function KpiCard({
  label,
  value,
  sub,
  badge,
  badgeClass,
}: {
  label: string;
  value: string;
  sub: string;
  badge: string;
  badgeClass: string;
}) {
  return (
    <div className="rounded-2xl border border-line bg-surface px-4 py-3.5 shadow-panel">
      <div className="text-[11px] font-semibold text-ink-secondary">{label}</div>
      <div className="mt-1.5 whitespace-nowrap font-mono text-[26px] font-bold leading-none tracking-tight text-ink">
        {value}
      </div>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-2 text-[11px] text-ink-muted">
        <span>{sub}</span>
        <span className={`rounded-full px-2 py-0.5 text-[10.5px] font-semibold ${badgeClass}`}>{badge}</span>
      </div>
    </div>
  );
}

function CaseRow({
  item,
  active,
  onSelect,
}: {
  item: EvalCaseItem;
  active: boolean;
  onSelect: () => void;
}) {
  const pass = item.status === "PASS";
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-current={active ? "true" : undefined}
      className={`relative block w-full border-b border-line/70 px-4 py-3 text-left transition ${
        active ? "bg-accent-soft/55" : "hover:bg-subtle/55"
      }`}
    >
      {active && <span className="absolute inset-y-0 left-0 w-[3px] bg-accent" />}
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-xs font-semibold text-ink">
            <span className="mr-1.5 font-mono text-ink-muted">{item.code}</span>
            {item.question}
          </div>
          <div className="mt-1 text-[10.5px] text-ink-muted">{item.type}</div>
        </div>
        <span
          className={`shrink-0 rounded-full px-1.5 py-0.5 text-[10px] font-bold ${
            pass ? "bg-aligned-soft text-aligned" : "bg-conflict-soft text-conflict"
          }`}
        >
          {item.status}
        </span>
      </div>
    </button>
  );
}

function CaseDetail({ item, run }: { item: EvalCaseItem; run: EvalRun }) {
  const pass = item.status === "PASS";
  const traceForWaterfall: TraceRecord = {
    id: item.trace_id || item.id,
    kind: "ask",
    kb_id: run.kb_id,
    label: item.title,
    model_label: item.model_label,
    status: "ok",
    total_ms: item.total_ms,
    ttft_ms: item.ttft_ms,
    llm_calls: item.llm_calls,
    input_tokens: item.input_tokens,
    output_tokens: item.output_tokens,
    total_tokens: item.total_tokens,
    usage_reported: item.usage_reported,
    citation_count: item.citation_count,
    hallucinated_citation_count: item.hallucinated_count,
    tool_rounds: item.tool_rounds,
    fast_path: item.fast_path,
    spans: item.spans ?? [],
    citations: item.citations ?? [],
    evidence: item.evidence ?? [],
    created_at: run.created_at,
  };
  const title = item.question || item.title;
  return (
    <div>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-[21px] font-bold tracking-tight text-ink">
              Case {item.code}: {title}
            </h2>
            <span
              className={`rounded-full px-2 py-0.5 text-[11px] font-bold ${
                pass ? "bg-aligned-soft text-aligned" : "bg-conflict-soft text-conflict"
              }`}
            >
              {item.status}
            </span>
          </div>
          <p className="mt-1 text-xs text-ink-muted">
            单模型归因诊断：左侧看期望章节与事实点核查，右侧看模型回答与引用校验
          </p>
        </div>
        <button
          type="button"
          disabled
          title="原文章节跳转将在后续版本补齐"
          className="cursor-not-allowed text-xs font-semibold text-accent opacity-70"
        >
          Open Source →
        </button>
      </div>

      <div className="mt-4">
        <TraceTimeList trace={traceForWaterfall} />
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-2">
        <section className="rounded-2xl border border-line bg-surface p-4">
          <h3 className="text-sm font-semibold text-ink">Expected &amp; FTS5 Retrieval</h3>
          <div className="mt-3 text-[10.5px] font-semibold uppercase tracking-[0.1em] text-ink-muted">
            Expected Sections
          </div>
          <div className="mt-2 space-y-1.5">
            {item.expected_sections.length === 0 ? (
              <div className="rounded-xl bg-subtle/45 px-3 py-2.5 text-xs text-ink-secondary">
                None (Trap · Should Refuse)
              </div>
            ) : (
              item.expected_sections.map((es) => (
                <div
                  key={`${es.doc_title}:${es.section_no}`}
                  className="flex items-center justify-between gap-2 rounded-xl bg-subtle/55 px-3 py-2 text-xs"
                >
                  <span className="min-w-0 truncate font-medium text-ink">
                    {es.doc_title} <span className="text-ink-muted">§{es.section_no}</span>
                  </span>
                  <span
                    className={`shrink-0 rounded-full px-2 py-0.5 text-[10.5px] font-semibold ${
                      es.retrieved ? "bg-aligned-soft text-aligned" : "bg-conflict-soft text-conflict"
                    }`}
                  >
                    {es.retrieved ? "✓ Retrieved" : "✗ Missed"}
                  </span>
                </div>
              ))
            )}
          </div>

          <div className="mt-4 text-[10.5px] font-semibold uppercase tracking-[0.1em] text-ink-muted">
            Required Facts Checklist
          </div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {item.required_facts.length === 0 ? (
              <span className="text-xs text-ink-muted">没有配置必含事实。</span>
            ) : (
              item.required_facts.map((fact, idx) => (
                <span
                  key={`${fact.text}-${idx}`}
                  className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-semibold ${
                    fact.hit
                      ? "border-aligned-border bg-aligned-soft/65 text-aligned"
                      : "border-conflict-border bg-conflict-soft/65 text-conflict"
                  }`}
                >
                  {fact.hit ? <Check className="h-3 w-3" /> : <X className="h-3 w-3" />}
                  {fact.hit ? `${fact.text}` : `${fact.text} (Missing)`}
                </span>
              ))
            )}
          </div>
        </section>

        <section className="rounded-2xl border border-line bg-surface p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-ink">
              Model Response · {item.model_label || run.model_label || "未知模型"}
            </h3>
            <span
              className={`rounded-full px-2 py-0.5 text-[10.5px] font-bold ${
                pass ? "bg-aligned-soft text-aligned" : "bg-conflict-soft text-conflict"
              }`}
            >
              {pass ? "✓ PASS" : "✕ FAIL"}
            </span>
          </div>

          {item.issues.length > 0 && (
            <div className="mt-3 flex flex-wrap gap-1.5">
              {item.issues.map((issue, idx) => (
                <span
                  key={`${issue}-${idx}`}
                  className="rounded-lg border border-conflict-border bg-conflict-soft/65 px-2 py-1 text-[11px] font-medium text-conflict"
                >
                  {issue}
                </span>
              ))}
            </div>
          )}

          {(item.citations ?? []).length > 0 && (
            <div className="mt-3 flex flex-wrap gap-1.5">
              {item.citations.map((c) => (
                <span
                  key={c.marker}
                  className="rounded-md bg-accent-soft px-2 py-0.5 font-mono text-[11px] font-semibold text-accent"
                >
                  [{c.marker}] {c.doc_title} §{c.section_no}
                </span>
              ))}
            </div>
          )}

          <div className="mt-3 whitespace-pre-wrap rounded-xl border border-line bg-subtle/45 px-3.5 py-3 text-xs leading-relaxed text-ink-secondary">
            {item.answer || "模型没有返回回答。"}
          </div>

          {(item.total_ms > 0 || item.total_tokens > 0) && (
            <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-ink-muted">
              <span>总耗时 {formatLatency(item.total_ms)}</span>
              <span>·</span>
              <span>
                {item.usage_reported
                  ? `${formatCount(item.input_tokens)} in / ${formatCount(item.output_tokens)} out tok`
                  : "Token 未上报"}
              </span>
              {item.hallucinated_count > 0 && (
                <>
                  <span>·</span>
                  <span className="text-conflict">{item.hallucinated_count} 个编造引用已过滤</span>
                </>
              )}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
