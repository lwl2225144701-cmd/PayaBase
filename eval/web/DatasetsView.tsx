import { useMemo, useState } from "react";
import { Database, Download, Loader2, Search, Sparkles } from "lucide-react";
import type { EvalDataset } from "@/types";

interface DatasetsViewProps {
  datasets: EvalDataset[];
  selectedDatasetId: string;
  loading: boolean;
  onSelectDataset: (id: string) => void;
}

export function DatasetsView({
  datasets,
  selectedDatasetId,
  loading,
  onSelectDataset,
}: DatasetsViewProps) {
  const dataset = datasets.find((d) => d.id === selectedDatasetId) ?? datasets[0] ?? null;
  const [search, setSearch] = useState("");
  const [typeFilter, setTypeFilter] = useState("all");

  const types = useMemo(() => {
    const seen = new Set<string>();
    for (const c of dataset?.cases ?? []) seen.add(c.type);
    return Array.from(seen);
  }, [dataset]);

  const cases = useMemo(() => {
    if (!dataset) return [];
    const q = search.trim().toLowerCase();
    return dataset.cases.filter((c) => {
      if (typeFilter !== "all" && c.type !== typeFilter) return false;
      if (!q) return true;
      return `${c.code} ${c.question} ${c.required_facts.join(" ")} ${c.expected_sections
        .map((s) => s.doc_title)
        .join(" ")}`
        .toLowerCase()
        .includes(q);
    });
  }, [dataset, search, typeFilter]);

  const exportDataset = () => {
    if (!dataset) return;
    const blob = new Blob([JSON.stringify(dataset, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${dataset.name}.json`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  if (loading && datasets.length === 0) {
    return (
      <div className="flex min-h-[520px] items-center justify-center gap-2 text-xs text-ink-muted">
        <Loader2 className="h-4 w-4 animate-spin" />
        正在读取评测题库…
      </div>
    );
  }

  if (!dataset) {
    return (
      <div className="flex min-h-[520px] flex-col items-center justify-center rounded-2xl border border-line bg-surface text-center shadow-panel">
        <Database className="mb-2 h-6 w-6 text-ink-muted" />
        <div className="text-sm font-semibold text-ink-secondary">还没有评测题库</div>
        <p className="mt-1 max-w-sm text-xs leading-relaxed text-ink-muted">
          M1 的调用记录不会自动变成评测题；题库需要包含问题、期望章节、必含事实和期望行为。
        </p>
      </div>
    );
  }

  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        {datasets.map((d) => (
          <button
            key={d.id}
            type="button"
            onClick={() => onSelectDataset(d.id)}
            aria-pressed={d.id === dataset.id}
            className={`inline-flex items-center gap-2 rounded-2xl border px-3.5 py-2 text-xs font-semibold transition ${
              d.id === dataset.id
                ? "border-accent-border bg-accent-soft text-accent"
                : "border-line bg-surface text-ink-secondary hover:border-line-strong hover:text-ink"
            }`}
          >
            <Database className="h-3.5 w-3.5" />
            {d.name}
            <span className="rounded-full bg-surface/65 px-1.5 py-0.5 font-mono text-[10px] text-ink-muted">
              {d.cases.length}
            </span>
          </button>
        ))}
        <span className="ml-auto text-[11px] text-ink-muted">
          题库用于 Benchmarks 评测；调用记录不会自动变成题目。
        </span>
      </div>

      <div className="mt-4 overflow-hidden rounded-2xl border border-line bg-surface shadow-panel">
        <div className="border-b border-line px-4 py-4 md:px-6">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-lg font-bold tracking-tight text-ink">{dataset.name}</h2>
                <span className="rounded-full bg-subtle px-2 py-0.5 text-[10.5px] font-semibold text-ink-secondary">
                  {dataset.cases.length} cases
                </span>
              </div>
              <p className="mt-1 max-w-2xl text-xs leading-relaxed text-ink-muted">
                {dataset.description || "基于当前知识库的评测题库。"}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled
                title="一键 AI 出题将在后续版本补齐"
                className="inline-flex cursor-not-allowed items-center gap-1.5 rounded-xl border border-line bg-surface px-3 py-1.5 text-[11px] font-semibold text-ink-muted opacity-60"
              >
                <Sparkles className="h-3.5 w-3.5" />
                AI Auto-Generate Cases
              </button>
              <button
                type="button"
                onClick={exportDataset}
                className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-surface px-3 py-1.5 text-[11px] font-semibold text-ink-secondary transition hover:border-line-strong hover:text-ink"
              >
                <Download className="h-3.5 w-3.5" />
                Export JSON
              </button>
            </div>
          </div>

          <div className="mt-4 flex flex-wrap items-center gap-2">
            <div className="inline-flex items-center gap-1 rounded-xl border border-line bg-subtle/60 p-1">
              <button
                type="button"
                onClick={() => setTypeFilter("all")}
                className={`rounded-lg px-2.5 py-1 text-[11px] font-semibold ${
                  typeFilter === "all" ? "bg-surface text-accent shadow-2xs" : "text-ink-muted"
                }`}
              >
                All
              </button>
              {types.map((t) => (
                <button
                  key={t}
                  type="button"
                  onClick={() => setTypeFilter(t)}
                  className={`rounded-lg px-2.5 py-1 text-[11px] font-semibold ${
                    typeFilter === t ? "bg-surface text-accent shadow-2xs" : "text-ink-muted"
                  }`}
                >
                  {t}
                </button>
              ))}
            </div>
            <div className="relative ml-auto w-full sm:w-72">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search questions, sources..."
                aria-label="搜索题库"
                className="w-full rounded-xl border border-line bg-subtle/50 py-1.5 pl-8 pr-3 text-xs text-ink outline-none placeholder:text-ink-muted focus:border-accent-border focus:bg-surface"
              />
            </div>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full min-w-[880px] border-collapse text-left text-xs">
            <thead>
              <tr className="border-b border-line text-[10.5px] uppercase tracking-[0.08em] text-ink-muted">
                <th className="px-4 py-3 font-semibold md:px-6">#</th>
                <th className="px-3 py-3 font-semibold">Type</th>
                <th className="px-3 py-3 font-semibold">Question</th>
                <th className="px-3 py-3 font-semibold">Expected Sources</th>
                <th className="px-3 py-3 font-semibold">Required Facts / Keywords</th>
                <th className="px-3 py-3 font-semibold">Behavior</th>
                <th className="px-4 py-3 text-right font-semibold md:px-6">Open</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line/70">
              {cases.map((c) => (
                <tr key={c.id} className="align-top hover:bg-subtle/35">
                  <td className="px-4 py-3 font-mono text-[11px] text-ink-secondary md:px-6">{c.code}</td>
                  <td className="px-3 py-3">
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10.5px] font-semibold ${
                        c.type === "Trap"
                          ? "bg-[#FFF6E5] text-[#A36A00]"
                          : c.type === "Cross-Doc"
                            ? "bg-gap-soft text-gap"
                            : "bg-accent-soft text-accent"
                      }`}
                    >
                      {c.type}
                    </span>
                  </td>
                  <td className="max-w-[360px] px-3 py-3 text-xs font-medium leading-relaxed text-ink">
                    {c.question}
                  </td>
                  <td className="max-w-[220px] px-3 py-3 text-[11px] leading-relaxed text-ink-secondary">
                    {c.expected_sections.length > 0
                      ? c.expected_sections.map((s) => `${s.doc_title} §${s.section_no}`).join("；")
                      : "None（期望拒答）"}
                  </td>
                  <td className="max-w-[250px] px-3 py-3 text-[11px] leading-relaxed text-ink-secondary">
                    {c.required_facts.length > 0 ? c.required_facts.join("；") : "—"}
                  </td>
                  <td className="px-3 py-3 text-[11px] text-ink-secondary">
                    {c.expected_behavior === "refuse" ? "Refusal" : "Answer"}
                  </td>
                  <td className="px-4 py-3 text-right text-[11px] text-ink-muted md:px-6">
                    在 Benchmarks 中评测
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {cases.length === 0 && (
          <div className="px-4 py-10 text-center text-xs text-ink-muted">没有匹配的题目。</div>
        )}
      </div>
    </div>
  );
}
