import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowUp,
  CheckCircle2,
  Download,
  FileText,
  Layers,
  ListChecks,
  Loader2,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Sparkles,
  Table2,
  X,
} from "lucide-react";
import { useI18n } from "@/lib/i18n";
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
  activeCitationId?: string;
  onGenerate: (instruction?: string) => void;
  onExportMD: (d: Deliverable) => void;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement, instanceId: string) => void;
  onOpenSources: () => void;
  onPreviewDoc: (docId: string, docTitle: string) => void;
}

const KIND_ICON: Record<DeliverableKind, typeof Table2> = {
  conflict_matrix: Table2,
  key_rules: ListChecks,
  one_page_brief: FileText,
  flashcards: Layers,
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
  activeCitationId,
  onGenerate,
  onExportMD,
  onCitationClick,
  onOpenSources,
  onPreviewDoc,
}: DeliverablePanelProps) {
  const { t } = useI18n();
  const Icon = KIND_ICON[kind];
  const [refineOpen, setRefineOpen] = useState(false);
  const [refineText, setRefineText] = useState("");
  const refineInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    setRefineOpen(false);
    setRefineText("");
  }, [kind]);

  useEffect(() => {
    if (refineOpen) {
      refineInputRef.current?.focus();
    }
  }, [refineOpen]);

  const submitRefine = () => {
    const trimmed = refineText.trim();
    if (!trimmed) return;
    setRefineOpen(false);
    setRefineText("");
    onGenerate(trimmed);
  };

  const meta =
    kind === "conflict_matrix"
      ? {
          label: t.delivConflictLabel,
          short: t.delivConflictShort,
          description: t.delivConflictDesc,
          cta: t.delivConflictCta,
        }
      : kind === "key_rules"
        ? {
            label: t.delivRulesLabel,
            short: t.delivRulesShort,
            description: t.delivRulesDesc,
            cta: t.delivRulesCta,
          }
        : kind === "one_page_brief"
          ? {
              label: t.delivBriefLabel,
              short: t.delivBriefShort,
              description: t.delivBriefDesc,
              cta: t.delivBriefCta,
            }
          : {
              label: t.delivFlashcardsLabel,
              short: t.delivFlashcardsShort,
              description: t.delivFlashcardsDesc,
              cta: t.delivFlashcardsCta,
            };

  if (generating) {
    const scope = liveScope ?? {
      scoped_docs: scopedDocIds.length > 0 ? scopedDocIds.length : docs.length,
      total_docs: docs.length,
      fts_ms: 0,
      fast_path: false,
    };
    return (
      <div className="ceramic-card rounded-[16px] p-6 md:p-7">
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
            <span>{t.generatingText(meta.short, progressChars)}</span>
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

  if (!deliverable) {
    const scopeLabel =
      scopedDocIds.length > 0
        ? t.scopeSelectedText(scopedDocIds.length, docs.length)
        : t.scopeAllText(docs.length);

    return (
      <div className="ceramic-card flex flex-col items-center justify-center rounded-[16px] px-6 py-16 text-center">
        <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl border border-line bg-surface text-accent shadow-card">
          <Icon className="h-5 w-5" />
        </div>
        <h2 className="text-[20px] font-semibold tracking-[-0.02em] text-ink">{meta.label}</h2>
        <p className="mt-2 max-w-lg text-[13.5px] leading-relaxed text-ink-secondary">
          {meta.description}
        </p>

        <div className="mt-5 inline-flex items-center gap-2 rounded-full border border-line/80 bg-subtle/70 px-3.5 py-1.5 text-xs text-ink-secondary">
          <span>{kbName}</span>
          <span>·</span>
          <button
            type="button"
            onClick={onOpenSources}
            className="font-medium text-accent hover:underline"
          >
            {scopeLabel}
          </button>
        </div>

        <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
          <button
            type="button"
            onClick={() => onGenerate()}
            className="sapphire-enamel inline-flex items-center gap-2 rounded-xl px-5 py-2.5 text-[13.5px] font-medium"
          >
            <Sparkles className="h-4 w-4" />
            <span>{meta.cta}</span>
          </button>
        </div>
        <p className="mt-3 text-[11.5px] text-ink-muted">{t.coldStartFootnote}</p>
      </div>
    );
  }

  const citationMap = new Map(deliverable.citations.map((c) => [c.marker, c]));
  const handleMarkerClick = (marker: string, el: HTMLElement, instanceId: string) => {
    const cit = citationMap.get(marker);
    if (cit) onCitationClick(cit, el, instanceId);
  };

  const latencyStr =
    deliverable.latency_ms < 1000
      ? `${deliverable.latency_ms}ms`
      : `${(deliverable.latency_ms / 1000).toFixed(1)}s`;

  return (
    <div className="ceramic-card rounded-[16px] p-5 md:p-7">
      {/* Top Scoped Verification Bar + Stale Notice + Lightweight Refine / Regenerate / Export */}
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3 border-b border-line/70 pb-3.5">
        <div className="flex flex-wrap items-center gap-2.5">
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
              className="inline-flex items-center gap-1.5 rounded-full border border-warn-border bg-warn-soft px-2.5 py-0.5 text-[11.5px] font-medium text-warn transition hover:opacity-90"
            >
              <AlertTriangle className="h-3 w-3" />
              <span>{t.staleNotice}</span>
            </button>
          )}
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setRefineOpen((v) => !v)}
            className={[
              "inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[12.5px] font-medium transition",
              refineOpen
                ? "bg-accent-soft text-accent"
                : "text-[#475569] hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink",
            ].join(" ")}
            title={t.refineDeliverable}
          >
            <SlidersHorizontal className="h-3.5 w-3.5" />
            <span>{t.refineBtn}</span>
          </button>
          <button
            type="button"
            onClick={() => onGenerate()}
            className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[12.5px] font-medium text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={t.regenerate}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{t.regenerate}</span>
          </button>
          <button
            type="button"
            onClick={() => onExportMD(deliverable)}
            className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[12.5px] font-medium text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
          >
            <Download className="h-3.5 w-3.5" />
            <span>{t.exportMD}</span>
          </button>
        </div>
      </div>

      {/* Expandable Single-Line Refine Bar (Enter submits, Esc collapses) */}
      {refineOpen && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            submitRefine();
          }}
          className="animate-pop-in input-capsule mb-5 flex items-center gap-2 rounded-xl px-3.5 py-2"
        >
          <input
            ref={refineInputRef}
            type="text"
            value={refineText}
            onChange={(e) => setRefineText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                setRefineOpen(false);
              }
            }}
            placeholder={t.refineInputPlaceholder}
            className="min-w-0 flex-1 bg-transparent text-[13.5px] text-ink outline-none placeholder:text-ink-muted"
          />
          <button
            type="submit"
            disabled={!refineText.trim()}
            className="sapphire-enamel inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-xs font-medium disabled:pointer-events-none disabled:opacity-40"
          >
            <ArrowUp className="h-3.5 w-3.5" />
            <span>{t.refineApplyBtn}</span>
          </button>
          <button
            type="button"
            onClick={() => setRefineOpen(false)}
            className="rounded-lg p-1 text-ink-muted transition hover:bg-subtle hover:text-ink"
            aria-label={t.cancel}
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </form>
      )}

      {/* Render Structured View or Graceful Markdown Fallback */}
      {deliverable.format === "markdown" || !deliverable.content ? (
        <div>
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-xl font-bold tracking-tight text-ink">{deliverable.title}</h2>
            <span className="rounded-full border border-line bg-subtle px-2.5 py-0.5 text-[11px] font-medium text-ink-secondary">
              {t.markdownFallbackBadge}
            </span>
          </div>
          <MarkdownView
            content={deliverable.markdown_text}
            citationScopeId={deliverable.id}
            activeCitationId={activeCitationId}
            onCitationClick={handleMarkerClick}
          />
        </div>
      ) : kind === "conflict_matrix" ? (
        <ConflictMatrixView
          payload={deliverable.content as ConflictMatrixPayload}
          citations={deliverable.citations}
          activeCitationId={activeCitationId}
          onCitationClick={onCitationClick}
        />
      ) : kind === "key_rules" ? (
        <KeyRulesView
          payload={deliverable.content as KeyRulesPayload}
          citations={deliverable.citations}
          activeCitationId={activeCitationId}
          onCitationClick={onCitationClick}
        />
      ) : kind === "one_page_brief" ? (
        <OnePageBriefView
          payload={deliverable.content as OnePageBriefPayload}
          citations={deliverable.citations}
          activeCitationId={activeCitationId}
          onCitationClick={onCitationClick}
        />
      ) : (
        <FlashcardsView
          payload={deliverable.content as FlashcardsPayload}
          citations={deliverable.citations}
          activeCitationId={activeCitationId}
          onCitationClick={onCitationClick}
        />
      )}

      {/* Subtle Metadata Footer */}
      <div className="mt-6 flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-3 text-[11.5px] text-ink-muted">
        <div className="flex flex-wrap items-center gap-2">
          {deliverable.model_label && <span>{t.modelMeta(deliverable.model_label)}</span>}
          {deliverable.latency_ms > 0 && (
            <>
              <span>·</span>
              <span>{t.latencyMeta(latencyStr)}</span>
            </>
          )}
          <span>·</span>
          <span>{t.citationsMeta(deliverable.citations.length)}</span>
          {deliverable.instruction && (
            <>
              <span>·</span>
              <span className="max-w-[260px] truncate text-accent">
                {t.instructionMeta(deliverable.instruction)}
              </span>
            </>
          )}
        </div>
        <span>{t.clickAnyCitationHint}</span>
      </div>
    </div>
  );
}

// ==================== 1. Conflict Matrix ====================

function ConflictMatrixView({
  payload,
  citations,
  activeCitationId,
  onCitationClick,
}: {
  payload: ConflictMatrixPayload;
  citations: Citation[];
  activeCitationId?: string;
  onCitationClick: (c: Citation, el: HTMLElement, instanceId: string) => void;
}) {
  const { t } = useI18n();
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
      <div className="mb-4 flex flex-wrap items-baseline gap-x-4 gap-y-2">
        <h2 className="text-[20px] font-bold tracking-tight text-ink">
          {payload.title || t.delivConflictLabel}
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
            <span>{t.countConflicts(counts.conflict)}</span>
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
            <span>{t.countAligned(counts.aligned)}</span>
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
            <span>{t.countGap(counts.gap)}</span>
          </button>
          {statusFilter !== "all" && (
            <button
              type="button"
              onClick={() => setStatusFilter("all")}
              className="text-xs text-accent hover:underline"
            >
              {t.showAll}
            </button>
          )}
        </div>
      </div>

      {payload.summary && (
        <p className="mb-4 text-[13.5px] text-ink-secondary dark:text-[#D4D4D8]">
          <InlineCitedText
            text={payload.summary}
            citations={citations}
            activeCitationId={activeCitationId}
            onCitationClick={onCitationClick}
          />
        </p>
      )}

      <div className="scrollbar-thin overflow-x-auto rounded-xl border border-line dark:bg-[#141416]">
        <table className="w-full min-w-[720px] border-collapse text-left">
          <thead className="sticky top-0 z-10 bg-[#F7F9FD]/95 backdrop-blur-sm dark:bg-[#1C1C20]/95">
            <tr className="border-b border-line text-[12.5px] font-semibold text-ink-secondary dark:text-[#D4D4D8]">
              <th className="w-[19%] px-4 py-3">{t.colTopic}</th>
              {(payload.columns ?? []).map((col, ci) => (
                <th key={ci} className="px-4 py-3">
                  <InlineCitedText
                    text={col}
                    citations={citations}
                    activeCitationId={activeCitationId}
                    onCitationClick={onCitationClick}
                  />
                </th>
              ))}
              <th className="w-[100px] px-4 py-3">{t.colStatus}</th>
              <th className="w-[23%] px-4 py-3">{t.colImpact}</th>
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
                    active ? "bg-accent-soft/35" : "hover:bg-subtle/40 dark:hover:bg-white/[0.03]",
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
                      activeCitationId={activeCitationId}
                      onCitationClick={onCitationClick}
                    />
                  </td>
                  {(row.values ?? []).map((val, vi) => (
                    <td
                      key={vi}
                      className="px-4 py-3.5 align-top leading-relaxed text-ink-secondary dark:text-[#D4D4D8]"
                    >
                      <InlineCitedText
                        text={val}
                        citations={citations}
                        activeCitationId={activeCitationId}
                        onCitationClick={onCitationClick}
                      />
                    </td>
                  ))}
                  <td className="px-4 py-3.5 align-top">
                    <StatusPill status={row.status} />
                  </td>
                  <td className="px-4 py-3.5 align-top leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                    <InlineCitedText
                      text={row.impact}
                      citations={citations}
                      activeCitationId={activeCitationId}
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
  const { t } = useI18n();
  if (status === "conflict") {
    return (
      <span className="inline-flex items-center rounded-full border border-conflict-border bg-conflict-soft px-2.5 py-0.5 text-[12px] font-semibold text-conflict">
        {t.statusConflict}
      </span>
    );
  }
  if (status === "aligned") {
    return (
      <span className="inline-flex items-center rounded-full border border-aligned-border bg-aligned-soft px-2.5 py-0.5 text-[12px] font-semibold text-aligned">
        {t.statusAligned}
      </span>
    );
  }
  return (
    <span className="inline-flex items-center rounded-full border border-gap-border bg-gap-soft px-2.5 py-0.5 text-[12px] font-semibold text-gap">
      {t.statusGap}
    </span>
  );
}

// ==================== 2. Key Rules ====================

function KeyRulesView({
  payload,
  citations,
  activeCitationId,
  onCitationClick,
}: {
  payload: KeyRulesPayload;
  citations: Citation[];
  activeCitationId?: string;
  onCitationClick: (c: Citation, el: HTMLElement, instanceId: string) => void;
}) {
  const { t } = useI18n();
  const [selectedCat, setSelectedCat] = useState<string>("all");
  const groups = payload.groups ?? [];
  const visibleGroups =
    selectedCat === "all" ? groups : groups.filter((g) => g.category === selectedCat);

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="text-[20px] font-bold tracking-tight text-ink">
          {payload.title || t.delivRulesLabel}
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
              {t.allGroups}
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
            activeCitationId={activeCitationId}
            onCitationClick={onCitationClick}
          />
        </p>
      )}

      <div className="space-y-5">
        {visibleGroups.map((group, gi) => (
          <section
            key={`${group.category}-${gi}`}
            className="overflow-hidden rounded-xl border border-line dark:bg-[#141416]"
          >
            <div className="flex items-center justify-between border-b border-line bg-subtle/60 px-4 py-2.5 dark:bg-[#1C1C20]">
              <h3 className="text-[13.5px] font-bold text-ink">{group.category}</h3>
              <span className="text-[11.5px] text-ink-muted">
                {t.rulesCount(group.rules.length)}
              </span>
            </div>
            <div className="divide-y divide-line/70">
              {group.rules.map((r, ri) => (
                <div
                  key={`${r.rule}-${ri}`}
                  className="grid gap-3 px-4 py-3.5 transition hover:bg-subtle/30 dark:hover:bg-white/[0.03] md:grid-cols-[200px_160px_1fr]"
                >
                  <div className="flex items-start gap-2">
                    <SeverityPill severity={r.severity} />
                    <span className="text-[13.5px] font-semibold text-ink">{r.rule}</span>
                  </div>
                  <div>
                    <span className="inline-block rounded-lg border border-line bg-subtle/70 px-2.5 py-1 font-mono text-[12.5px] font-semibold text-ink dark:bg-[#252529]">
                      {r.threshold || "—"}
                    </span>
                  </div>
                  <div className="space-y-1.5 text-[13.5px] leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                    <div>
                      <InlineCitedText
                        text={r.detail}
                        citations={citations}
                        activeCitationId={activeCitationId}
                        onCitationClick={onCitationClick}
                      />
                    </div>
                    {r.exception && (
                      <div className="rounded-lg border border-aligned-border/70 bg-aligned-soft/45 px-2.5 py-1 text-xs text-ink-secondary">
                        <span className="mr-1.5 font-semibold text-aligned">
                          {t.exceptionPrefix}
                        </span>
                        <InlineCitedText
                          text={r.exception}
                          citations={citations}
                          activeCitationId={activeCitationId}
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
  const { t } = useI18n();
  if (severity === "must") {
    return (
      <span className="mt-0.5 shrink-0 rounded-md border border-conflict-border bg-conflict-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-conflict">
        {t.severityMust}
      </span>
    );
  }
  if (severity === "exception") {
    return (
      <span className="mt-0.5 shrink-0 rounded-md border border-aligned-border bg-aligned-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-aligned">
        {t.severityException}
      </span>
    );
  }
  return (
    <span className="mt-0.5 shrink-0 rounded-md border border-gap-border bg-gap-soft px-1.5 py-0.5 text-[10.5px] font-semibold text-gap">
      {t.severityRecommended}
    </span>
  );
}

// ==================== 3. One-Page Brief ====================

function OnePageBriefView({
  payload,
  citations,
  activeCitationId,
  onCitationClick,
}: {
  payload: OnePageBriefPayload;
  citations: Citation[];
  activeCitationId?: string;
  onCitationClick: (c: Citation, el: HTMLElement, instanceId: string) => void;
}) {
  const { t } = useI18n();
  return (
    <div className="space-y-5">
      <h2 className="text-[20px] font-bold tracking-tight text-ink">
        {payload.title || t.delivBriefLabel}
      </h2>

      {payload.tldr && (
        <div className="rounded-xl border border-accent-border bg-accent-soft/45 p-4">
          <div className="mb-1 text-[11px] font-bold uppercase tracking-wider text-accent">
            {t.tldrHeading}
          </div>
          <p className="text-[14px] leading-relaxed text-ink">
            <InlineCitedText
              text={payload.tldr}
              citations={citations}
              activeCitationId={activeCitationId}
              onCitationClick={onCitationClick}
            />
          </p>
        </div>
      )}

      {payload.metrics && payload.metrics.length > 0 && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {payload.metrics.map((m, i) => (
            <div key={i} className="rounded-xl border border-line bg-subtle/40 p-3.5 dark:bg-[#141416]">
              <div className="text-[11.5px] font-medium text-ink-muted">{m.label}</div>
              <div className="mt-1 flex items-baseline justify-between gap-2">
                <span className="text-[17px] font-bold tracking-tight text-ink">{m.value}</span>
                {m.citation && (
                  <InlineCitedText
                    text={m.citation}
                    citations={citations}
                    activeCitationId={activeCitationId}
                    onCitationClick={onCitationClick}
                  />
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {payload.sections && payload.sections.length > 0 && (
        <div className="grid gap-4 md:grid-cols-2">
          {payload.sections.map((sec, i) => (
            <section key={i} className="rounded-xl border border-line bg-surface p-4 dark:bg-[#141416]">
              <h3 className="mb-2.5 text-[14px] font-bold text-ink">{sec.heading}</h3>
              <ul className="space-y-2 text-[13.5px] leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                {(sec.bullets ?? []).map((b, bi) => (
                  <li key={bi} className="flex gap-2">
                    <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-accent" />
                    <span>
                      <InlineCitedText
                        text={b}
                        citations={citations}
                        activeCitationId={activeCitationId}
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

      {((payload.risks && payload.risks.length > 0) ||
        (payload.next_steps && payload.next_steps.length > 0)) && (
        <div className="grid gap-4 md:grid-cols-2">
          {payload.risks && payload.risks.length > 0 && (
            <section className="rounded-xl border border-conflict-border/80 bg-conflict-soft/35 p-4">
              <h3 className="mb-2 text-[13px] font-bold text-conflict">{t.risksHeading}</h3>
              <ul className="space-y-1.5 text-[13px] leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                {payload.risks.map((r, i) => (
                  <li key={i}>
                    •{" "}
                    <InlineCitedText
                      text={r}
                      citations={citations}
                      activeCitationId={activeCitationId}
                      onCitationClick={onCitationClick}
                    />
                  </li>
                ))}
              </ul>
            </section>
          )}
          {payload.next_steps && payload.next_steps.length > 0 && (
            <section className="rounded-xl border border-aligned-border/80 bg-aligned-soft/35 p-4">
              <h3 className="mb-2 text-[13px] font-bold text-aligned">{t.nextStepsHeading}</h3>
              <ul className="space-y-1.5 text-[13px] leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                {payload.next_steps.map((s, i) => (
                  <li key={i}>
                    •{" "}
                    <InlineCitedText
                      text={s}
                      citations={citations}
                      activeCitationId={activeCitationId}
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
  activeCitationId,
  onCitationClick,
}: {
  payload: FlashcardsPayload;
  citations: Citation[];
  activeCitationId?: string;
  onCitationClick: (c: Citation, el: HTMLElement, instanceId: string) => void;
}) {
  const { t } = useI18n();
  const [revealed, setRevealed] = useState<Record<number, boolean>>({});
  const [mastered, setMastered] = useState<Record<number, boolean>>({});
  const [onlyUnmastered, setOnlyUnmastered] = useState(false);

  const cards = payload.cards ?? [];
  const masteredCount = Object.values(mastered).filter(Boolean).length;

  const toggleReveal = (i: number) => setRevealed((prev) => ({ ...prev, [i]: !prev[i] }));
  const toggleMastered = (i: number) => setMastered((prev) => ({ ...prev, [i]: !prev[i] }));

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[20px] font-bold tracking-tight text-ink">
            {payload.title || t.delivFlashcardsLabel}
          </h2>
          {payload.summary && (
            <p className="mt-1 text-[13px] text-ink-secondary">{payload.summary}</p>
          )}
        </div>
        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-full bg-aligned-soft px-2.5 py-1 font-semibold text-aligned">
            {t.masteredProgress(masteredCount, cards.length)}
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
            {onlyUnmastered ? t.showAll : t.onlyUnmastered}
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
            <span>{t.flipAll}</span>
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
                    ? "border-accent-border bg-surface shadow-card dark:bg-[#141416]"
                    : "border-line bg-subtle/30 hover:border-line-strong hover:bg-surface dark:bg-[#141416]/65 dark:hover:bg-[#141416]",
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
                    <span>{isDone ? t.mastered : t.markMastered}</span>
                  </button>
                </div>

                <div
                  onClick={() => toggleReveal(idx)}
                  className="cursor-pointer text-[14px] font-semibold leading-relaxed text-ink"
                >
                  {card.question}
                </div>

                {isOpen && (
                  <div className="animate-pop-in mt-3 border-t border-line/80 pt-3 text-[13.5px] leading-relaxed text-ink-secondary dark:text-[#D4D4D8]">
                    <InlineCitedText
                      text={card.answer}
                      citations={citations}
                      activeCitationId={activeCitationId}
                      onCitationClick={onCitationClick}
                    />
                    {card.key_point && (
                      <div className="mt-2.5 rounded-lg bg-subtle/80 px-2.5 py-1.5 text-xs font-medium text-ink dark:bg-[#252529]">
                        {t.keyPointPrefix}
                        {card.key_point}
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
                  {isOpen ? t.hideAnswer : t.revealAnswer}
                </button>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
