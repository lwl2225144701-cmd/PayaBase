import { useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  FileText,
  Layers,
  ListChecks,
  Loader2,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Table2,
} from "lucide-react";
import type {
  Citation,
  ConflictMatrixPayload,
  Deliverable,
  DeliverableKind,
  DocumentItem,
  FlashcardsPayload,
  KeyRulesPayload,
  OnePageBriefPayload,
  ScopeMeta,
} from "@/types";
import { InlineCitedText } from "./InlineCitedText";
import { MarkdownView } from "./MarkdownView";
import { ScopedBanner } from "./ScopedBanner";

interface DeliverablePanelProps {
  kind: DeliverableKind;
  kbName: string;
  docs: DocumentItem[];
  scopedDocIds: string[];
  deliverable?: Deliverable;
  generating: boolean;
  liveScope: ScopeMeta | null;
  progressChars: number;
  activeCitationMarker?: string;
  onGenerate: (instruction?: string) => void;
  onExportMD: (d: Deliverable) => void;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement) => void;
  onOpenSources: () => void;
  onPreviewDoc: (docId: string, docTitle: string) => void;
}

const KIND_META: Record<
  DeliverableKind,
  { label: string; subtitle: string; description: string; cta: string; icon: typeof Table2 }
> = {
  conflict_matrix: {
    label: "Cross-Document Conflict Matrix",
    subtitle: "跨文档冲突矩阵",
    description:
      "自动比对多篇文档中的关键参数、阈值、期限与条款口径，标出 Conflict / Aligned / Gap 并精确溯源到章节行号。",
    cta: "一键生成 Conflict Matrix",
    icon: Table2,
  },
  key_rules: {
    label: "Key Rules",
    subtitle: "核心规则速查表",
    description:
      "提炼硬性指标、审批红线、建议标准与豁免例外条款，按主题分组，每条规则直接绑定原文出处。",
    cta: "一键生成 Key Rules",
    icon: ListChecks,
  },
  one_page_brief: {
    label: "One-Page Brief",
    subtitle: "一页纸综述",
    description:
      "将多份文档浓缩为可直接汇报或评审的结构化简报：TL;DR 核心结论、关键指标、要点板块与风险行动项。",
    cta: "一键生成 One-Page Brief",
    icon: FileText,
  },
  flashcards: {
    label: "Flashcards",
    subtitle: "复盘与核查闪卡",
    description:
      "提炼高频考点、易混淆数值与上线/评审前必查条款，支持交互翻转核对与掌握进度追踪。",
    cta: "一键生成 Flashcards",
    icon: Layers,
  },
};

export function DeliverablePanel({
  kind,
  kbName,
  docs,
  scopedDocIds,
  deliverable,
  generating,
  liveScope,
  progressChars,
  activeCitationMarker,
  onGenerate,
  onExportMD,
  onCitationClick,
  onOpenSources,
  onPreviewDoc,
}: DeliverablePanelProps) {
  const meta = KIND_META[kind];
  const Icon = meta.icon;

  // Generating state (with live 18ms SQLite FTS5 scope verification pill!)
  if (generating) {
    const scope = liveScope ?? {
      scoped_docs: scopedDocIds.length > 0 ? scopedDocIds.length : docs.length,
      total_docs: docs.length,
      fts_ms: 0,
      fast_path: false,
    };
    return (
      <div className="p-6 md:p-7">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <ScopedBanner
            scopedCount={scope.scoped_docs}
            totalCount={scope.total_docs}
            ftsMS={scope.fts_ms}
            fastPath={scope.fast_path}
            scopedDocIds={scope.scoped_doc_ids}
            scopedDocTitles={scope.scoped_doc_titles}
            docs={docs}
            running
          />
          <span className="inline-flex items-center gap-1.5 text-xs font-medium text-accent">
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
            <span>
              正在核验原文并生成 {meta.subtitle}
              {progressChars > 0 ? ` · 已生成 ${progressChars} 字` : "..."}
            </span>
          </span>
        </div>

        <div className="mt-6 space-y-3">
          <div className="h-7 w-64 animate-pulse rounded-lg bg-subtle" />
          <div className="h-10 w-full animate-pulse rounded-xl bg-subtle/80" />
          <div className="h-14 w-full animate-pulse rounded-xl bg-subtle/60" />
          <div className="h-14 w-full animate-pulse rounded-xl bg-subtle/60" />
          <div className="h-14 w-5/6 animate-pulse rounded-xl bg-subtle/40" />
        </div>
      </div>
    );
  }

  // Cold-Start state (no snapshot yet — never auto-burn tokens!)
  if (!deliverable) {
    const scopeLabel =
      scopedDocIds.length > 0
        ? `当前已选 ${scopedDocIds.length} / ${docs.length} 篇文档`
        : `当前范围：全部 ${docs.length} 篇文档`;

    return (
      <div className="flex flex-col items-center justify-center px-6 py-16 text-center">
        <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl border border-accent-border bg-accent-soft text-accent">
          <Icon className="h-6 w-6" />
        </div>
        <h2 className="text-lg font-bold tracking-tight text-ink">{meta.label}</h2>
        <p className="mt-1.5 max-w-lg text-[13.5px] leading-relaxed text-ink-secondary">
          {meta.description}
        </p>

        <div className="mt-5 inline-flex items-center gap-2 rounded-full border border-line bg-subtle/60 px-3.5 py-1.5 text-xs text-ink-secondary">
          <span>{kbName}</span>
          <span>·</span>
          <button
            type="button"
            onClick={onOpenSources}
            className="font-semibold text-accent hover:underline"
          >
            {scopeLabel}
          </button>
        </div>

        <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
          <button
            type="button"
            onClick={() => onGenerate()}
            className="inline-flex items-center gap-2 rounded-xl bg-accent px-5 py-2.5 text-[13.5px] font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover"
          >
            <Sparkles className="h-4 w-4" />
            <span>{meta.cta}</span>
          </button>
        </div>
        <p className="mt-3 text-[11.5px] text-ink-muted">
          首次进入不会自动消耗 Token；生成后将快照缓存在本地 SQLite，再次切换秒开
        </p>
      </div>
    );
  }

  const citationMap = new Map(deliverable.citations.map((c) => [c.marker, c]));

  const handleMarkerClick = (marker: string, el: HTMLElement) => {
    const cit = citationMap.get(marker);
    if (cit) onCitationClick(cit, el);
  };

  return (
    <div className="p-5 md:p-7">
      {/* Top Scoped Verification Bar + Stale Notice + Export .md */}
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <ScopedBanner
            scopedCount={deliverable.scoped_doc_count}
            totalCount={deliverable.total_doc_count}
            ftsMS={deliverable.fts_ms}
            scopedDocIds={deliverable.scoped_doc_ids}
            docs={docs}
            onOpenSources={onOpenSources}
            onPreviewDoc={onPreviewDoc}
          />

          {deliverable.is_stale && (
            <button
              type="button"
              onClick={() => onGenerate()}
              className="inline-flex items-center gap-1.5 rounded-full border border-warn-border bg-warn-soft px-3 py-1 text-[12px] font-semibold text-warn transition hover:opacity-90"
            >
              <AlertTriangle className="h-3.5 w-3.5" />
              <span>资料已变更，重新生成</span>
            </button>
          )}
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => onGenerate()}
            className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-surface px-3 py-1.5 text-xs font-medium text-ink-secondary transition hover:border-line-strong hover:text-ink"
            title="基于当前范围重新生成"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            <span>重新生成</span>
          </button>
          <button
            type="button"
            onClick={() => onExportMD(deliverable)}
            className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-surface px-3.5 py-1.5 text-xs font-semibold text-ink transition hover:border-line-strong hover:bg-subtle/60"
          >
            <Download className="h-3.5 w-3.5 text-ink-secondary" />
            <span>Export .md</span>
          </button>
        </div>
      </div>

      {/* Render Structured View or Graceful Markdown Fallback */}
      {deliverable.format === "markdown" || !deliverable.content ? (
        <div>
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-xl font-bold tracking-tight text-ink">{deliverable.title}</h2>
            <span className="rounded-full border border-line bg-subtle px-2.5 py-0.5 text-[11px] font-medium text-ink-secondary">
              Markdown 兼容视图 · 引用已核验
            </span>
          </div>
          <MarkdownView
            content={deliverable.markdown_text}
            activeCitationMarker={activeCitationMarker}
            onCitationClick={handleMarkerClick}
          />
        </div>
      ) : kind === "conflict_matrix" ? (
        <ConflictMatrixView
          payload={deliverable.content as ConflictMatrixPayload}
          citations={deliverable.citations}
          activeMarker={activeCitationMarker}
          onCitationClick={onCitationClick}
        />
      ) : kind === "key_rules" ? (
        <KeyRulesView
          payload={deliverable.content as KeyRulesPayload}
          citations={deliverable.citations}
          activeMarker={activeCitationMarker}
          onCitationClick={onCitationClick}
        />
      ) : kind === "one_page_brief" ? (
        <OnePageBriefView
          payload={deliverable.content as OnePageBriefPayload}
          citations={deliverable.citations}
          activeMarker={activeCitationMarker}
          onCitationClick={onCitationClick}
        />
      ) : (
        <FlashcardsView
          payload={deliverable.content as FlashcardsPayload}
          citations={deliverable.citations}
          activeMarker={activeCitationMarker}
          onCitationClick={onCitationClick}
        />
      )}

      {/* Subtle Metadata Footer */}
      <div className="mt-6 flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-3 text-[11.5px] text-ink-muted">
        <div className="flex flex-wrap items-center gap-2">
          {deliverable.model_label && <span>模型：{deliverable.model_label}</span>}
          {deliverable.latency_ms > 0 && (
            <>
              <span>·</span>
              <span>
                耗时{" "}
                {deliverable.latency_ms < 1000
                  ? `${deliverable.latency_ms}ms`
                  : `${(deliverable.latency_ms / 1000).toFixed(1)}s`}
              </span>
            </>
          )}
          <span>·</span>
          <span>{deliverable.citations.length} 处原文核验引用</span>
          {deliverable.instruction && (
            <>
              <span>·</span>
              <span className="max-w-[260px] truncate text-accent">
                指令：{deliverable.instruction}
              </span>
            </>
          )}
        </div>
        <span>点击任意 [Sn] 即可就地核验章节与行号</span>
      </div>
    </div>
  );
}

// ==================== 1. Conflict Matrix ====================

function ConflictMatrixView({
  payload,
  citations,
  activeMarker,
  onCitationClick,
}: {
  payload: ConflictMatrixPayload;
  citations: Citation[];
  activeMarker?: string;
  onCitationClick: (c: Citation, el: HTMLElement) => void;
}) {
  const [statusFilter, setStatusFilter] = useState<"all" | "conflict" | "aligned" | "gap">("all");
  const [selectedRow, setSelectedRow] = useState<number>(0);

  const counts = useMemo(() => {
    let conflict = 0;
    let aligned = 0;
    let gap = 0;
    for (const r of payload.rows ?? []) {
      if (r.status === "conflict") conflict++;
      else if (r.status === "aligned") aligned++;
      else gap++;
    }
    return { conflict, aligned, gap };
  }, [payload.rows]);

  const rows = useMemo(() => {
    const all = payload.rows ?? [];
    if (statusFilter === "all") return all;
    return all.filter((r) => r.status === statusFilter);
  }, [payload.rows, statusFilter]);

  const toggleFilter = (target: "conflict" | "aligned" | "gap") => {
    setStatusFilter((prev) => (prev === target ? "all" : target));
    setSelectedRow(0);
  };

  return (
    <div>
      {/* Title + Inline Semantic Status Counters (matching concept image) */}
      <div className="mb-4 flex flex-wrap items-baseline gap-x-4 gap-y-2">
        <h2 className="text-[20px] font-bold tracking-tight text-ink">
          {payload.title || "Cross-Document Conflict Matrix"}
        </h2>
        <div className="flex flex-wrap items-center gap-3 text-[12.5px] font-medium">
          <button
            type="button"
            onClick={() => toggleFilter("conflict")}
            className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 transition ${
              statusFilter === "conflict"
                ? "bg-conflict-soft text-conflict ring-1 ring-conflict-border"
                : "text-ink-secondary hover:text-conflict"
            }`}
          >
            <span className="h-2 w-2 rounded-full bg-conflict" />
            <span>{counts.conflict} Conflicts</span>
          </button>
          <button
            type="button"
            onClick={() => toggleFilter("aligned")}
            className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 transition ${
              statusFilter === "aligned"
                ? "bg-aligned-soft text-aligned ring-1 ring-aligned-border"
                : "text-ink-secondary hover:text-aligned"
            }`}
          >
            <span className="h-2 w-2 rounded-full bg-aligned" />
            <span>{counts.aligned} Aligned</span>
          </button>
          <button
            type="button"
            onClick={() => toggleFilter("gap")}
            className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 transition ${
              statusFilter === "gap"
                ? "bg-gap-soft text-gap ring-1 ring-gap-border"
                : "text-ink-secondary hover:text-gap"
            }`}
          >
            <span className="h-2 w-2 rounded-full bg-gap" />
            <span>{counts.gap} Gap</span>
          </button>
          {statusFilter !== "all" && (
            <button
              type="button"
              onClick={() => setStatusFilter("all")}
              className="text-xs text-accent hover:underline"
            >
              显示全部
            </button>
          )}
        </div>
      </div>

      {payload.summary && (
        <p className="mb-4 text-[13.5px] text-ink-secondary">
          <InlineCitedText
            text={payload.summary}
            citations={citations}
            activeMarker={activeMarker}
            onCitationClick={onCitationClick}
          />
        </p>
      )}

      {/* Clean Minimal Matrix Table */}
      <div className="scrollbar-thin overflow-x-auto rounded-xl border border-line">
        <table className="w-full min-w-[720px] border-collapse text-left">
          <thead>
            <tr className="border-b border-line bg-subtle/70 text-[12.5px] font-semibold text-ink-secondary">
              <th className="px-4 py-3 w-[19%]">Topic / Requirement</th>
              {(payload.columns ?? []).map((col, ci) => (
                <th key={ci} className="px-4 py-3">
                  <InlineCitedText
                    text={col}
                    citations={citations}
                    activeMarker={activeMarker}
                    onCitationClick={onCitationClick}
                  />
                </th>
              ))}
              <th className="px-4 py-3 w-[110px]">Status</th>
              <th className="px-4 py-3 w-[23%]">Impact</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line/80 text-[13.5px]">
            {rows.map((row, idx) => {
              const active = selectedRow === idx;
              return (
                <tr
                  key={`${row.topic}-${idx}`}
                  onClick={() => setSelectedRow(idx)}
                  className={[
                    "cursor-pointer transition",
                    active ? "bg-accent-soft/35" : "hover:bg-subtle/40",
                  ].join(" ")}
                >
                  <td
                    className={[
                      "px-4 py-3.5 align-top font-semibold text-ink",
                      active ? "border-l-[3px] border-l-accent pl-[13px]" : "",
                    ].join(" ")}
                  >
                    <InlineCitedText
                      text={row.topic}
                      citations={citations}
                      activeMarker={activeMarker}
                      onCitationClick={onCitationClick}
                    />
                  </td>
                  {(row.values ?? []).map((val, vi) => (
                    <td key={vi} className="px-4 py-3.5 align-top leading-relaxed text-ink-secondary">
                      <InlineCitedText
                        text={val}
                        citations={citations}
                        activeMarker={activeMarker}
                        onCitationClick={onCitationClick}
                      />
                    </td>
                  ))}
                  <td className="px-4 py-3.5 align-top">
                    <StatusPill status={row.status} />
                  </td>
                  <td className="px-4 py-3.5 align-top leading-relaxed text-ink-secondary">
                    <InlineCitedText
                      text={row.impact}
                      citations={citations}
                      activeMarker={activeMarker}
                      onCitationClick={onCitationClick}
                    />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function StatusPill({ status }: { status: "conflict" | "aligned" | "gap" }) {
  if (status === "conflict") {
    return (
      <span className="inline-flex items-center rounded-full border border-conflict-border bg-conflict-soft px-2.5 py-0.5 text-[12px] font-semibold text-conflict">
        Conflict
      </span>
    );
  }
  if (status === "aligned") {
    return (
      <span className="inline-flex items-center rounded-full border border-aligned-border bg-aligned-soft px-2.5 py-0.5 text-[12px] font-semibold text-aligned">
        Aligned
      </span>
    );
  }
  return (
    <span className="inline-flex items-center rounded-full border border-gap-border bg-gap-soft px-2.5 py-0.5 text-[12px] font-semibold text-gap">
      Gap
    </span>
  );
}

// ==================== 2. Key Rules ====================

function KeyRulesView({
  payload,
  citations,
  activeMarker,
  onCitationClick,
}: {
  payload: KeyRulesPayload;
  citations: Citation[];
  activeMarker?: string;
  onCitationClick: (c: Citation, el: HTMLElement) => void;
}) {
  const [selectedCat, setSelectedCat] = useState<string>("all");
  const groups = payload.groups ?? [];
  const visibleGroups =
    selectedCat === "all" ? groups : groups.filter((g) => g.category === selectedCat);

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="text-[20px] font-bold tracking-tight text-ink">
          {payload.title || "核心规则速查表"}
        </h2>
        {groups.length > 1 && (
          <div className="flex flex-wrap gap-1.5">
            <button
              type="button"
              onClick={() => setSelectedCat("all")}
              className={`rounded-full px-2.5 py-1 text-xs font-medium transition ${
                selectedCat === "all"
                  ? "bg-accent-soft text-accent"
                  : "bg-subtle text-ink-secondary hover:text-ink"
              }`}
            >
              全部分组
            </button>
            {groups.map((g) => (
              <button
                key={g.category}
                type="button"
                onClick={() => setSelectedCat(g.category)}
                className={`rounded-full px-2.5 py-1 text-xs font-medium transition ${
                  selectedCat === g.category
                    ? "bg-accent-soft text-accent"
                    : "bg-subtle text-ink-secondary hover:text-ink"
                }`}
              >
                {g.category}
              </button>
            ))}
          </div>
        )}
      </div>

      {payload.summary && (
        <p className="mb-5 text-[13.5px] text-ink-secondary">
          <InlineCitedText
            text={payload.summary}
            citations={citations}
            activeMarker={activeMarker}
            onCitationClick={onCitationClick}
          />
        </p>
      )}

      <div className="space-y-5">
        {visibleGroups.map((group, gi) => (
          <section key={`${group.category}-${gi}`} className="rounded-xl border border-line overflow-hidden">
            <div className="flex items-center justify-between border-b border-line bg-subtle/60 px-4 py-2.5">
              <h3 className="text-[13.5px] font-bold text-ink">{group.category}</h3>
              <span className="text-[11.5px] text-ink-muted">{group.rules.length} 条规则</span>
            </div>
            <div className="divide-y divide-line/70">
              {group.rules.map((r, ri) => (
                <div
                  key={`${r.rule}-${ri}`}
                  className="grid gap-3 px-4 py-3.5 transition hover:bg-subtle/30 md:grid-cols-[200px_160px_1fr]"
                >
                  <div className="flex items-start gap-2">
                    <SeverityPill severity={r.severity} />
                    <span className="text-[13.5px] font-semibold text-ink">{r.rule}</span>
                  </div>
                  <div>
                    <span className="inline-block rounded-lg border border-line bg-subtle/70 px-2.5 py-1 font-mono text-[12.5px] font-semibold text-ink">
                      {r.threshold || "—"}
                    </span>
                  </div>
                  <div className="space-y-1.5 text-[13.5px] leading-relaxed text-ink-secondary">
                    <div>
                      <InlineCitedText
                        text={r.detail}
                        citations={citations}
                        activeMarker={activeMarker}
                        onCitationClick={onCitationClick}
                      />
                    </div>
                    {r.exception && (
                      <div className="rounded-lg border border-aligned-border/70 bg-aligned-soft/45 px-2.5 py-1 text-xs text-ink-secondary">
                        <span className="mr-1.5 font-semibold text-aligned">豁免/例外：</span>
                        <InlineCitedText
                          text={r.exception}
                          citations={citations}
                          activeMarker={activeMarker}
                          onCitationClick={onCitationClick}
                        />
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  );
}

function SeverityPill({ severity }: { severity: "must" | "recommended" | "exception" }) {
  if (severity === "must") {
    return (
      <span className="mt-0.5 shrink-0 rounded-md border border-conflict-border bg-conflict-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-conflict">
        红线
      </span>
    );
  }
  if (severity === "exception") {
    return (
      <span className="mt-0.5 shrink-0 rounded-md border border-aligned-border bg-aligned-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-aligned">
        豁免
      </span>
    );
  }
  return (
    <span className="mt-0.5 shrink-0 rounded-md border border-gap-border bg-gap-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-gap">
      标准
    </span>
  );
}

// ==================== 3. One-Page Brief ====================

function OnePageBriefView({
  payload,
  citations,
  activeMarker,
  onCitationClick,
}: {
  payload: OnePageBriefPayload;
  citations: Citation[];
  activeMarker?: string;
  onCitationClick: (c: Citation, el: HTMLElement) => void;
}) {
  return (
    <div className="space-y-5">
      <h2 className="text-[20px] font-bold tracking-tight text-ink">
        {payload.title || "一页纸综述"}
      </h2>

      {/* Executive TL;DR */}
      {payload.tldr && (
        <div className="rounded-xl border border-accent-border bg-accent-soft/45 p-4">
          <div className="mb-1 text-[11px] font-bold uppercase tracking-wider text-accent">
            TL;DR 核心结论
          </div>
          <p className="text-[14px] leading-relaxed text-ink">
            <InlineCitedText
              text={payload.tldr}
              citations={citations}
              activeMarker={activeMarker}
              onCitationClick={onCitationClick}
            />
          </p>
        </div>
      )}

      {/* Key Metrics Strip */}
      {payload.metrics && payload.metrics.length > 0 && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {payload.metrics.map((m, i) => (
            <div key={i} className="rounded-xl border border-line bg-subtle/40 p-3.5">
              <div className="text-[11.5px] font-medium text-ink-muted">{m.label}</div>
              <div className="mt-1 flex items-baseline justify-between gap-2">
                <span className="text-[17px] font-bold tracking-tight text-ink">{m.value}</span>
                {m.citation && (
                  <InlineCitedText
                    text={m.citation}
                    citations={citations}
                    activeMarker={activeMarker}
                    onCitationClick={onCitationClick}
                  />
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Structured Sections */}
      {payload.sections && payload.sections.length > 0 && (
        <div className="grid gap-4 md:grid-cols-2">
          {payload.sections.map((sec, i) => (
            <section key={i} className="rounded-xl border border-line bg-surface p-4">
              <h3 className="mb-2.5 text-[14px] font-bold text-ink">{sec.heading}</h3>
              <ul className="space-y-2 text-[13.5px] leading-relaxed text-ink-secondary">
                {(sec.bullets ?? []).map((b, bi) => (
                  <li key={bi} className="flex gap-2">
                    <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-accent" />
                    <span>
                      <InlineCitedText
                        text={b}
                        citations={citations}
                        activeMarker={activeMarker}
                        onCitationClick={onCitationClick}
                      />
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}

      {/* Risks & Next Steps */}
      {((payload.risks && payload.risks.length > 0) ||
        (payload.next_steps && payload.next_steps.length > 0)) && (
        <div className="grid gap-4 md:grid-cols-2">
          {payload.risks && payload.risks.length > 0 && (
            <section className="rounded-xl border border-conflict-border/80 bg-conflict-soft/35 p-4">
              <h3 className="mb-2 text-[13px] font-bold text-conflict">风险与待决项</h3>
              <ul className="space-y-1.5 text-[13px] leading-relaxed text-ink-secondary">
                {payload.risks.map((r, i) => (
                  <li key={i}>
                    •{" "}
                    <InlineCitedText
                      text={r}
                      citations={citations}
                      activeMarker={activeMarker}
                      onCitationClick={onCitationClick}
                    />
                  </li>
                ))}
              </ul>
            </section>
          )}
          {payload.next_steps && payload.next_steps.length > 0 && (
            <section className="rounded-xl border border-aligned-border/80 bg-aligned-soft/35 p-4">
              <h3 className="mb-2 text-[13px] font-bold text-aligned">下一步建议</h3>
              <ul className="space-y-1.5 text-[13px] leading-relaxed text-ink-secondary">
                {payload.next_steps.map((s, i) => (
                  <li key={i}>
                    •{" "}
                    <InlineCitedText
                      text={s}
                      citations={citations}
                      activeMarker={activeMarker}
                      onCitationClick={onCitationClick}
                    />
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      )}
    </div>
  );
}

// ==================== 4. Flashcards ====================

function FlashcardsView({
  payload,
  citations,
  activeMarker,
  onCitationClick,
}: {
  payload: FlashcardsPayload;
  citations: Citation[];
  activeMarker?: string;
  onCitationClick: (c: Citation, el: HTMLElement) => void;
}) {
  const [revealed, setRevealed] = useState<Record<number, boolean>>({});
  const [mastered, setMastered] = useState<Record<number, boolean>>({});
  const [onlyUnmastered, setOnlyUnmastered] = useState(false);

  const cards = payload.cards ?? [];
  const masteredCount = Object.values(mastered).filter(Boolean).length;

  const toggleReveal = (i: number) =>
    setRevealed((prev) => ({ ...prev, [i]: !prev[i] }));

  const toggleMastered = (i: number) =>
    setMastered((prev) => ({ ...prev, [i]: !prev[i] }));

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[20px] font-bold tracking-tight text-ink">
            {payload.title || "复盘与核查闪卡"}
          </h2>
          {payload.summary && (
            <p className="mt-1 text-[13px] text-ink-secondary">{payload.summary}</p>
          )}
        </div>
        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-full bg-aligned-soft px-2.5 py-1 font-semibold text-aligned">
            已核查 {masteredCount} / {cards.length}
          </span>
          <button
            type="button"
            onClick={() => setOnlyUnmastered((v) => !v)}
            className={`rounded-lg border px-2.5 py-1 font-medium transition ${
              onlyUnmastered
                ? "border-accent-border bg-accent-soft text-accent"
                : "border-line text-ink-secondary hover:text-ink"
            }`}
          >
            {onlyUnmastered ? "显示全部" : "只看未掌握"}
          </button>
          <button
            type="button"
            onClick={() => {
              const allShown = cards.every((_, idx) => revealed[idx]);
              const next: Record<number, boolean> = {};
              cards.forEach((_, idx) => {
                next[idx] = !allShown;
              });
              setRevealed(next);
            }}
            className="inline-flex items-center gap-1 rounded-lg border border-line px-2.5 py-1 text-ink-secondary hover:text-ink"
          >
            <RotateCcw className="h-3 w-3" />
            <span>全部翻面</span>
          </button>
        </div>
      </div>

      <div className="grid gap-3.5 md:grid-cols-2">
        {cards.map((card, idx) => {
          if (onlyUnmastered && mastered[idx]) return null;
          const isOpen = !!revealed[idx];
          const isDone = !!mastered[idx];

          return (
            <div
              key={idx}
              className={[
                "flex flex-col justify-between rounded-xl border p-4 transition",
                isDone
                  ? "border-aligned-border bg-aligned-soft/20"
                  : isOpen
                    ? "border-accent-border bg-surface shadow-card"
                    : "border-line bg-subtle/30 hover:border-line-strong hover:bg-surface",
              ].join(" ")}
            >
              <div>
                <div className="mb-2 flex items-center justify-between gap-2">
                  <span className="rounded-md bg-accent-soft px-2 py-0.5 text-[11px] font-semibold text-accent">
                    {card.tag || `Card #${idx + 1}`}
                  </span>
                  <button
                    type="button"
                    onClick={() => toggleMastered(idx)}
                    className={`inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium transition ${
                      isDone
                        ? "bg-aligned-soft text-aligned"
                        : "text-ink-muted hover:bg-subtle hover:text-ink"
                    }`}
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    <span>{isDone ? "已掌握" : "标记掌握"}</span>
                  </button>
                </div>

                <div
                  onClick={() => toggleReveal(idx)}
                  className="cursor-pointer text-[14px] font-semibold leading-relaxed text-ink"
                >
                  {card.question}
                </div>

                {isOpen && (
                  <div className="animate-pop-in mt-3 border-t border-line/80 pt-3 text-[13.5px] leading-relaxed text-ink-secondary">
                    <InlineCitedText
                      text={card.answer}
                      citations={citations}
                      activeMarker={activeMarker}
                      onCitationClick={onCitationClick}
                    />
                    {card.key_point && (
                      <div className="mt-2.5 rounded-lg bg-subtle/80 px-2.5 py-1.5 text-xs font-medium text-ink">
                        速记：{card.key_point}
                      </div>
                    )}
                  </div>
                )}
              </div>

              <div className="mt-3 pt-1">
                <button
                  type="button"
                  onClick={() => toggleReveal(idx)}
                  className="text-xs font-semibold text-accent hover:underline"
                >
                  {isOpen ? "收起答案" : "点击揭晓原文核验答案 →"}
                </button>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
