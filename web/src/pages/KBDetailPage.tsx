import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  ArrowLeft,
  BookOpen,
  FileText,
  ListTree,
  Loader2,
  Search,
  Trash2,
  Upload,
} from "lucide-react";
import { api } from "@/lib/api";
import { formatBytes, formatChars, formatTime } from "@/lib/format";
import type { DocSection, DocumentItem, KnowledgeBase, SearchResponse } from "@/types";
import { MarkdownView } from "@/components/MarkdownView";
import { useToast } from "@/components/Toast";

type TabKey = "docs" | "search";

export function KBDetailPage() {
  const { kbId = "" } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const { toast } = useToast();

  const [kb, setKB] = useState<KnowledgeBase | null>(null);
  const [docs, setDocs] = useState<DocumentItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);

  const [tab, setTab] = useState<TabKey>("docs");
  const [docFilter, setDocFilter] = useState("");
  const [selectedDocId, setSelectedDocId] = useState<string>("");
  const [sections, setSections] = useState<DocSection[]>([]);
  const [loadingSections, setLoadingSections] = useState(false);
  const [highlightSectionNo, setHighlightSectionNo] = useState<number>(0);

  // Instant FTS5 search state
  const [searchQuery, setSearchQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [searchResult, setSearchResult] = useState<SearchResponse | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const sectionRefs = useRef<Record<number, HTMLDivElement | null>>({});

  const loadKBAndDocs = useCallback(async () => {
    if (!kbId) return;
    setLoading(true);
    try {
      const [kbData, docList] = await Promise.all([api.getKB(kbId), api.listDocs(kbId)]);
      setKB(kbData);
      setDocs(docList);

      const paramDoc = searchParams.get("doc") ?? "";
      const paramSec = Number(searchParams.get("section") ?? "0") || 0;
      if (paramDoc && docList.some((d) => d.id === paramDoc)) {
        setSelectedDocId(paramDoc);
        setHighlightSectionNo(paramSec);
      } else if (docList.length > 0) {
        setSelectedDocId((prev) => (prev && docList.some((d) => d.id === prev) ? prev : docList[0].id));
      } else {
        setSelectedDocId("");
        setSections([]);
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载知识库失败", "error");
    } finally {
      setLoading(false);
    }
  }, [kbId, searchParams, toast]);

  useEffect(() => {
    void loadKBAndDocs();
  }, [loadKBAndDocs]);

  useEffect(() => {
    if (!kbId || !selectedDocId) {
      setSections([]);
      return;
    }
    let cancelled = false;
    setLoadingSections(true);
    api
      .getDocSections(kbId, selectedDocId)
      .then((list) => {
        if (!cancelled) {
          setSections(list);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          toast(err instanceof Error ? err.message : "加载文档章节失败", "error");
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingSections(false);
      });
    return () => {
      cancelled = true;
    };
  }, [kbId, selectedDocId, toast]);

  // Smooth scroll to highlighted section once sections load.
  useEffect(() => {
    if (!highlightSectionNo || loadingSections) return;
    const el = sectionRefs.current[highlightSectionNo];
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  }, [highlightSectionNo, loadingSections, sections]);

  const handleFilesUpload = async (fileList: FileList | File[]) => {
    const files = Array.from(fileList);
    if (files.length === 0 || !kbId) return;

    setUploading(true);
    let lastUploadedId = "";
    try {
      for (const file of files) {
        try {
          const res = await api.uploadDoc(kbId, file);
          lastUploadedId = res.data.id;
          if (res.meta.duplicate) {
            toast(`《${file.name}》内容已存在（自动去重）`, "info");
          } else {
            toast(`《${file.name}》入库完成（${res.meta.latency_ms}ms），立即可搜`, "success");
          }
        } catch (err) {
          toast(`《${file.name}》失败：${err instanceof Error ? err.message : "上传出错"}`, "error");
        }
      }
      const [kbData, docList] = await Promise.all([api.getKB(kbId), api.listDocs(kbId)]);
      setKB(kbData);
      setDocs(docList);
      if (lastUploadedId) {
        setTab("docs");
        setSelectedDocId(lastUploadedId);
        setHighlightSectionNo(0);
      }
    } finally {
      setUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const handleDeleteDoc = async (doc: DocumentItem, e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      await api.deleteDoc(kbId, doc.id);
      const nextDocs = docs.filter((d) => d.id !== doc.id);
      setDocs(nextDocs);
      if (selectedDocId === doc.id) {
        setSelectedDocId(nextDocs[0]?.id ?? "");
        setHighlightSectionNo(0);
      }
      const updatedKB = await api.getKB(kbId);
      setKB(updatedKB);
      toast(`已删除《${doc.title}》`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = searchQuery.trim();
    if (!q || !kbId) return;
    setSearching(true);
    try {
      const res = await api.searchKB(kbId, q, 12);
      setSearchResult(res);
    } catch (err) {
      toast(err instanceof Error ? err.message : "检索失败", "error");
    } finally {
      setSearching(false);
    }
  };

  const jumpToSection = (docId: string, secNo: number) => {
    setTab("docs");
    setSelectedDocId(docId);
    setHighlightSectionNo(secNo);
    setSearchParams({ doc: docId, section: String(secNo) }, { replace: true });
    window.setTimeout(() => {
      sectionRefs.current[secNo]?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 60);
  };

  const filteredDocs = docFilter.trim()
    ? docs.filter((d) => d.title.toLowerCase().includes(docFilter.trim().toLowerCase()))
    : docs;

  const selectedDoc = docs.find((d) => d.id === selectedDocId) ?? null;

  return (
    <div className="flex h-full min-h-0 flex-col">
      {/* Header */}
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200/80 px-5 py-3.5">
        <div className="flex min-w-0 items-center gap-3">
          <Link
            to="/kb"
            className="rounded-lg border border-slate-200 p-1.5 text-slate-500 transition hover:bg-slate-50 hover:text-slate-900"
            title="返回知识库列表"
          >
            <ArrowLeft className="h-4 w-4" />
          </Link>
          <div className="min-w-0">
            <h1 className="truncate text-base font-semibold text-slate-900">
              {kb?.name ?? "加载中..."}
            </h1>
            {kb && (
              <div className="text-xs text-slate-500">
                {kb.doc_count} 篇文档 · {formatChars(kb.total_chars)}
              </div>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {/* Tab Switch */}
          <div className="flex rounded-lg border border-slate-200 bg-slate-50 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setTab("docs")}
              className={[
                "inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium transition",
                tab === "docs" ? "bg-white text-indigo-700 shadow-xs" : "text-slate-600 hover:text-slate-900",
              ].join(" ")}
            >
              <BookOpen className="h-3.5 w-3.5" />
              <span>文档与原文</span>
            </button>
            <button
              type="button"
              onClick={() => setTab("search")}
              className={[
                "inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium transition",
                tab === "search" ? "bg-white text-indigo-700 shadow-xs" : "text-slate-600 hover:text-slate-900",
              ].join(" ")}
            >
              <Search className="h-3.5 w-3.5" />
              <span>即时全文检索</span>
            </button>
          </div>

          <input
            ref={fileInputRef}
            type="file"
            multiple
            accept=".md,.markdown,.txt,.docx,.pdf"
            className="hidden"
            onChange={(e) => {
              if (e.target.files) void handleFilesUpload(e.target.files);
            }}
          />
          <button
            type="button"
            disabled={uploading}
            onClick={() => fileInputRef.current?.click()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-700 disabled:opacity-50"
          >
            {uploading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Upload className="h-3.5 w-3.5" />}
            <span>{uploading ? "解析入库中..." : "上传文档"}</span>
          </button>
        </div>
      </header>

      {/* Main Tab Body */}
      {tab === "docs" ? (
        <div
          className="relative flex min-h-0 flex-1"
          onDragOver={(e) => {
            e.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragging(false);
            if (e.dataTransfer.files?.length) {
              void handleFilesUpload(e.dataTransfer.files);
            }
          }}
        >
          {dragging && (
            <div className="pointer-events-none absolute inset-3 z-20 flex items-center justify-center rounded-xl border-2 border-dashed border-indigo-400 bg-indigo-50/90 text-sm font-medium text-indigo-700 backdrop-blur-xs">
              松开即可上传并秒级入库（支持 .md / .txt / .docx / .pdf）
            </div>
          )}

          {/* Left Doc List */}
          <aside className="flex w-72 shrink-0 flex-col border-r border-slate-200/80 bg-slate-50/40">
            <div className="border-b border-slate-200/70 p-3">
              <div className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs">
                <Search className="h-3.5 w-3.5 text-slate-400" />
                <input
                  type="text"
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder="过滤文档标题..."
                  className="w-full bg-transparent outline-none"
                />
              </div>
            </div>

            <div className="scrollbar-thin flex-1 space-y-1 overflow-y-auto p-2">
              {loading ? (
                <div className="p-4 text-center text-xs text-slate-400">加载文档中...</div>
              ) : filteredDocs.length === 0 ? (
                <div className="p-6 text-center text-xs leading-relaxed text-slate-400">
                  {docs.length === 0
                    ? "暂无文档，点击右上角「上传文档」或直接拖拽文件到窗口中"
                    : "没有匹配的文档"}
                </div>
              ) : (
                filteredDocs.map((doc) => {
                  const active = doc.id === selectedDocId;
                  return (
                    <div
                      key={doc.id}
                      onClick={() => {
                        setSelectedDocId(doc.id);
                        setHighlightSectionNo(0);
                      }}
                      className={[
                        "group flex cursor-pointer items-start justify-between gap-2 rounded-lg p-2.5 text-xs transition",
                        active
                          ? "bg-white text-slate-900 shadow-xs ring-1 ring-indigo-200"
                          : "text-slate-600 hover:bg-white/80 hover:text-slate-900",
                      ].join(" ")}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="shrink-0 rounded bg-slate-200/70 px-1.5 py-0.5 font-mono text-[10px] uppercase text-slate-600">
                            {doc.file_type}
                          </span>
                          <span className="truncate font-medium">{doc.title}</span>
                        </div>
                        <div className="mt-1 flex items-center gap-2 text-[11px] text-slate-400">
                          <span>{formatChars(doc.char_count)}</span>
                          <span>·</span>
                          <span>{doc.section_count} 节</span>
                          <span>·</span>
                          <span>{formatBytes(doc.file_size)}</span>
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={(e) => void handleDeleteDoc(doc, e)}
                        className="rounded p-1 text-slate-400 opacity-0 transition hover:bg-red-50 hover:text-red-600 group-hover:opacity-100"
                        title="删除文档"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  );
                })
              )}
            </div>
          </aside>

          {/* Right Reader + Section Outline */}
          <div className="flex min-w-0 flex-1">
            {selectedDoc ? (
              <>
                <div className="scrollbar-thin min-w-0 flex-1 overflow-y-auto px-6 py-5">
                  <div className="mb-4 border-b border-slate-100 pb-3">
                    <h2 className="text-lg font-semibold text-slate-900">{selectedDoc.title}</h2>
                    <div className="mt-1 text-xs text-slate-400">
                      {formatChars(selectedDoc.char_count)} · {selectedDoc.section_count} 个自然章节 · 上传于{" "}
                      {formatTime(selectedDoc.created_at)}
                    </div>
                  </div>

                  {loadingSections ? (
                    <div className="flex items-center gap-2 py-12 text-xs text-slate-400">
                      <Loader2 className="h-4 w-4 animate-spin" />
                      <span>加载章节内容...</span>
                    </div>
                  ) : (
                    <div className="space-y-4">
                      {sections.map((sec) => {
                        const highlighted = highlightSectionNo === sec.section_no;
                        return (
                          <div
                            key={sec.id}
                            ref={(el) => {
                              sectionRefs.current[sec.section_no] = el;
                            }}
                            className={[
                              "rounded-xl border p-4 transition",
                              highlighted
                                ? "border-indigo-400 bg-indigo-50/40 ring-2 ring-indigo-100"
                                : "border-slate-200/70 bg-white",
                            ].join(" ")}
                          >
                            <div className="mb-2 flex items-center justify-between gap-2 text-[11px] text-slate-400">
                              <span className="font-medium text-indigo-600">
                                第 {sec.section_no} 节 · {sec.heading}
                              </span>
                              <span className="font-mono">
                                行 {sec.start_line}–{sec.end_line} · {sec.char_count} 字
                              </span>
                            </div>
                            <MarkdownView content={sec.content} />
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* Right TOC Outline */}
                {selectedDoc.outline.length > 1 && (
                  <aside className="scrollbar-thin hidden w-56 shrink-0 overflow-y-auto border-l border-slate-200/70 bg-slate-50/30 p-3 xl:block">
                    <div className="mb-2 flex items-center gap-1.5 px-2 text-xs font-semibold text-slate-600">
                      <ListTree className="h-3.5 w-3.5" />
                      <span>章节目录</span>
                    </div>
                    <div className="space-y-1">
                      {selectedDoc.outline.map((item) => (
                        <button
                          key={item.section_no}
                          type="button"
                          onClick={() => jumpToSection(selectedDoc.id, item.section_no)}
                          className={[
                            "block w-full truncate rounded-md px-2 py-1.5 text-left text-xs transition",
                            highlightSectionNo === item.section_no
                              ? "bg-indigo-50 font-medium text-indigo-700"
                              : "text-slate-600 hover:bg-slate-100 hover:text-slate-900",
                          ].join(" ")}
                          title={item.heading}
                        >
                          <span className="mr-1 font-mono text-[10px] text-slate-400">
                            {item.section_no}.
                          </span>
                          {item.heading}
                        </button>
                      ))}
                    </div>
                  </aside>
                )}
              </>
            ) : (
              <div className="flex flex-1 flex-col items-center justify-center p-8 text-center text-slate-400">
                <FileText className="mb-2 h-10 w-10 opacity-40" />
                <div className="text-sm font-medium text-slate-600">选择或上传一份文档开始预览</div>
                <p className="mt-1 text-xs">支持直接把 `.md` / `.txt` / `.docx` / `.pdf` 拖入窗口</p>
              </div>
            )}
          </div>
        </div>
      ) : (
        /* Tab 2: Instant FTS5 Full-Text Search */
        <div className="scrollbar-thin flex-1 overflow-y-auto p-6">
          <div className="mx-auto max-w-3xl">
            <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
              <div className="flex flex-1 items-center gap-2 rounded-xl border border-slate-200 bg-white px-3.5 py-2.5 shadow-xs focus-within:border-indigo-400 focus-within:ring-2 focus-within:ring-indigo-100">
                <Search className="h-4 w-4 text-slate-400" />
                <input
                  type="text"
                  autoFocus
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder="输入中英文关键词测试 SQLite FTS5 毫秒检索..."
                  className="w-full bg-transparent text-sm outline-none"
                />
              </div>
              <button
                type="submit"
                disabled={searching || !searchQuery.trim()}
                className="rounded-xl bg-indigo-600 px-5 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700 disabled:opacity-50"
              >
                {searching ? "检索中..." : "搜索"}
              </button>
            </form>

            {searchResult && (
              <div className="mt-5">
                <div className="mb-3 flex items-center justify-between text-xs text-slate-500">
                  <span>
                    关键词「{searchResult.query}」共命中 <strong>{searchResult.total}</strong> 个章节
                  </span>
                  <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 font-mono text-emerald-700">
                    耗时 {searchResult.latency_ms} ms
                  </span>
                </div>

                {searchResult.hits.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-200 p-10 text-center text-sm text-slate-400">
                    未找到匹配的章节，可尝试缩短或更换关键词
                  </div>
                ) : (
                  <div className="space-y-3">
                    {searchResult.hits.map((hit, idx) => (
                      <div
                        key={hit.section_id}
                        onClick={() => jumpToSection(hit.doc_id, hit.section_no)}
                        className="cursor-pointer rounded-xl border border-slate-200 bg-white p-4 shadow-xs transition hover:border-indigo-300 hover:shadow-md"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                          <div className="flex items-center gap-2 font-medium text-slate-900">
                            <span className="rounded bg-indigo-100 px-1.5 py-0.5 font-mono text-[11px] text-indigo-700">
                              #{idx + 1}
                            </span>
                            <span>{hit.doc_title}</span>
                            <span className="text-slate-400">›</span>
                            <span className="text-indigo-600">{hit.heading}</span>
                          </div>
                          <span className="font-mono text-[11px] text-slate-400">
                            第 {hit.section_no} 节 · 行 {hit.start_line}–{hit.end_line} · BM25 {hit.score.toFixed(2)}
                          </span>
                        </div>
                        <p className="mt-2 whitespace-pre-wrap text-xs leading-relaxed text-slate-600">
                          {hit.snippet}
                        </p>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
