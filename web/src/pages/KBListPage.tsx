import { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  ArrowUpRight,
  BookOpen,
  Compass,
  FileText,
  FolderOpen,
  Library,
  MessageSquareText,
  Pencil,
  Plus,
  Search,
  Trash2,
  X,
  Zap,
} from "lucide-react";
import { api } from "@/lib/api";
import { formatChars, formatTime } from "@/lib/format";
import type { KnowledgeBase } from "@/types";
import { useToast } from "@/components/Toast";

export function KBListPage() {
  const { toast } = useToast();
  const navigate = useNavigate();

  const [kbs, setKBs] = useState<KnowledgeBase[]>([]);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState("");

  const [modalOpen, setModalOpen] = useState(false);
  const [editingKB, setEditingKB] = useState<KnowledgeBase | null>(null);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [saving, setSaving] = useState(false);

  const [deletingKB, setDeletingKB] = useState<KnowledgeBase | null>(null);

  const loadKBs = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listKBs();
      setKBs(list);
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载知识库失败", "error");
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    void loadKBs();
  }, [loadKBs]);

  const stats = useMemo(() => {
    const totalDocs = kbs.reduce((acc, k) => acc + k.doc_count, 0);
    const totalChars = kbs.reduce((acc, k) => acc + k.total_chars, 0);
    const fastPathCount = kbs.filter((k) => k.total_chars > 0 && k.total_chars < 8000).length;
    return { totalKBs: kbs.length, totalDocs, totalChars, fastPathCount };
  }, [kbs]);

  const filteredKBs = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return kbs;
    return kbs.filter(
      (k) =>
        k.name.toLowerCase().includes(q) ||
        (k.description && k.description.toLowerCase().includes(q))
    );
  }, [kbs, filter]);

  const openCreate = () => {
    setEditingKB(null);
    setName("");
    setDescription("");
    setModalOpen(true);
  };

  const openEdit = (kb: KnowledgeBase, e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setEditingKB(kb);
    setName(kb.name);
    setDescription(kb.description);
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) {
      toast("请填写知识库名称", "error");
      return;
    }
    setSaving(true);
    try {
      if (editingKB) {
        const updated = await api.updateKB(editingKB.id, {
          name: name.trim(),
          description: description.trim(),
        });
        setKBs((prev) => prev.map((k) => (k.id === updated.id ? updated : k)));
        toast("藏书册信息已更新", "success");
      } else {
        const created = await api.createKB({
          name: name.trim(),
          description: description.trim(),
        });
        setKBs((prev) => [created, ...prev]);
        toast("藏书册创建成功", "success");
      }
      setModalOpen(false);
    } catch (err) {
      toast(err instanceof Error ? err.message : "保存失败", "error");
    } finally {
      setSaving(false);
    }
  };

  const confirmDelete = async () => {
    if (!deletingKB) return;
    try {
      await api.deleteKB(deletingKB.id);
      setKBs((prev) => prev.filter((k) => k.id !== deletingKB.id));
      toast(`已删除「${deletingKB.name}」`, "success");
      setDeletingKB(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  return (
    <div className="flex h-full flex-col bg-surface">
      {/* Editorial Top Header */}
      <header className="border-b border-line px-6 py-5 md:px-8">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <div className="inline-flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-widest text-accent">
              <Library className="h-3.5 w-3.5" />
              <span>Knowledge Shelf</span>
            </div>
            <h1 className="mt-1 text-xl font-bold tracking-tight text-ink md:text-2xl">
              个人知识藏书
            </h1>
            <p className="mt-1 text-xs text-ink-secondary md:text-sm">
              按主题整理文档与笔记，纯本地 SQLite FTS5 秒级编目，对话时直读完整原文章节。
            </p>
          </div>

          <button
            type="button"
            onClick={openCreate}
            className="inline-flex items-center gap-2 rounded-xl bg-accent px-4 py-2.5 text-sm font-medium text-accent-fg shadow-card transition hover:bg-accent-hover"
          >
            <Plus className="h-4 w-4" />
            <span>新建知识库</span>
          </button>
        </div>

        {/* Summary Metrics + Search Bar */}
        {kbs.length > 0 && (
          <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <div className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-elevated px-3 py-1.5">
                <span className="text-ink-muted">藏书册</span>
                <strong className="font-semibold text-ink">{stats.totalKBs}</strong>
              </div>
              <div className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-elevated px-3 py-1.5">
                <span className="text-ink-muted">收录文档</span>
                <strong className="font-semibold text-ink">{stats.totalDocs} 篇</strong>
              </div>
              <div className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-elevated px-3 py-1.5">
                <span className="text-ink-muted">累计规模</span>
                <strong className="font-semibold text-ink">{formatChars(stats.totalChars)}</strong>
              </div>
              {stats.fastPathCount > 0 && (
                <div className="inline-flex items-center gap-1 rounded-lg border border-ok-border bg-ok-soft px-2.5 py-1.5 text-ok">
                  <Zap className="h-3.5 w-3.5" />
                  <span className="font-medium">{stats.fastPathCount} 个秒答直注库</span>
                </div>
              )}
            </div>

            <div className="flex w-full items-center gap-2 rounded-xl border border-line bg-elevated px-3 py-1.5 text-xs transition focus-within:border-accent sm:w-64">
              <Search className="h-3.5 w-3.5 text-ink-muted" />
              <input
                type="text"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder="筛选知识库..."
                className="w-full bg-transparent text-ink outline-none placeholder:text-ink-muted"
              />
              {filter && (
                <button
                  type="button"
                  onClick={() => setFilter("")}
                  className="text-ink-muted hover:text-ink"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </div>
          </div>
        )}
      </header>

      {/* Shelf Content */}
      <div className="scrollbar-thin flex-1 overflow-y-auto p-6 md:p-8">
        {loading ? (
          <div className="grid gap-5 sm:grid-cols-2 xl:grid-cols-3">
            {[1, 2, 3].map((n) => (
              <div
                key={n}
                className="h-48 animate-pulse rounded-2xl border border-line bg-subtle/60"
              />
            ))}
          </div>
        ) : kbs.length === 0 ? (
          <div className="paper-grid mx-auto mt-8 max-w-2xl rounded-2xl border border-line-strong/80 bg-elevated p-8 text-center shadow-card md:p-12">
            <div className="brand-badge mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl text-accent-fg shadow-card">
              <BookOpen className="h-7 w-7" />
            </div>
            <h2 className="text-lg font-bold text-ink">建立你的第一本知识藏书</h2>
            <p className="mx-auto mt-2 max-w-md text-xs leading-relaxed text-ink-secondary md:text-sm">
              无需配置复杂的切片参数与向量服务。拖入文档即可按自然标题编目，像翻阅纸质书一样随时检索与对话。
            </p>

            <div className="mx-auto mt-6 grid max-w-lg gap-2.5 text-left text-xs sm:grid-cols-3">
              <div className="rounded-xl border border-line bg-surface p-3">
                <div className="font-mono text-[11px] font-semibold text-accent">STEP 01</div>
                <div className="mt-1 font-semibold text-ink">创建主题藏书</div>
                <div className="mt-0.5 text-ink-muted">按项目、技术或规章分册管理</div>
              </div>
              <div className="rounded-xl border border-line bg-surface p-3">
                <div className="font-mono text-[11px] font-semibold text-accent">STEP 02</div>
                <div className="mt-1 font-semibold text-ink">拖入本地文档</div>
                <div className="mt-0.5 text-ink-muted">支持 MD / DOCX / PDF / TXT</div>
              </div>
              <div className="rounded-xl border border-line bg-surface p-3">
                <div className="font-mono text-[11px] font-semibold text-accent">STEP 03</div>
                <div className="mt-1 font-semibold text-ink">原文溯源问答</div>
                <div className="mt-0.5 text-ink-muted">每处结论均可核验对应章节</div>
              </div>
            </div>

            <button
              type="button"
              onClick={openCreate}
              className="mt-7 inline-flex items-center gap-2 rounded-xl bg-accent px-5 py-2.5 text-sm font-medium text-accent-fg shadow-card transition hover:bg-accent-hover"
            >
              <Plus className="h-4 w-4" />
              <span>立即创建知识库</span>
            </button>
          </div>
        ) : filteredKBs.length === 0 ? (
          <div className="py-16 text-center text-sm text-ink-muted">
            没有找到匹配「{filter}」的知识库
          </div>
        ) : (
          <div className="grid gap-5 sm:grid-cols-2 xl:grid-cols-3">
            {filteredKBs.map((kb) => {
              const isEmpty = kb.doc_count === 0;
              const isFastPath = !isEmpty && kb.total_chars > 0 && kb.total_chars < 8000;
              const ratio = Math.min(100, Math.round((kb.total_chars / 8000) * 100));

              return (
                <Link
                  key={kb.id}
                  to={`/kb/${kb.id}`}
                  className="group relative flex flex-col justify-between overflow-hidden rounded-2xl border border-line bg-elevated p-5 shadow-card transition-all duration-200 hover:-translate-y-0.5 hover:border-accent-border hover:shadow-float"
                >
                  {/* Decorative Book Spine Bar */}
                  <span className="absolute inset-y-0 left-0 w-1.5 bg-accent/75 transition-all group-hover:w-2 group-hover:bg-accent" />

                  <div className="pl-2">
                    {/* Top Row: Badge + Edit/Delete */}
                    <div className="flex items-center justify-between gap-2">
                      {isEmpty ? (
                        <span className="inline-flex items-center gap-1 rounded-full border border-line bg-subtle px-2.5 py-0.5 text-[11px] font-medium text-ink-muted">
                          <FolderOpen className="h-3 w-3" />
                          空藏书 · 待添加
                        </span>
                      ) : isFastPath ? (
                        <span
                          className="inline-flex items-center gap-1 rounded-full border border-ok-border bg-ok-soft px-2.5 py-0.5 text-[11px] font-medium text-ok"
                          title="总字数 < 8000 字，对话时自动全文直注，零工具往返"
                        >
                          <Zap className="h-3 w-3" />
                          Fast Path 全量直注
                        </span>
                      ) : (
                        <span
                          className="inline-flex items-center gap-1 rounded-full border border-accent-border bg-accent-soft px-2.5 py-0.5 text-[11px] font-medium text-accent"
                          title="对话时由 Agent 结合目录大纲与 FTS5 精准翻阅章节"
                        >
                          <Compass className="h-3 w-3" />
                          Agentic 目录检索
                        </span>
                      )}

                      <div className="flex items-center gap-1 opacity-0 transition group-hover:opacity-100">
                        <button
                          type="button"
                          onClick={(e) => openEdit(kb, e)}
                          className="rounded-lg p-1.5 text-ink-muted hover:bg-subtle hover:text-ink"
                          title="编辑信息"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={(e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            setDeletingKB(kb);
                          }}
                          className="rounded-lg p-1.5 text-ink-muted hover:bg-danger-soft hover:text-danger"
                          title="删除知识库"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>

                    {/* Title & Description */}
                    <h2 className="mt-3 line-clamp-1 text-[17px] font-bold tracking-tight text-ink transition group-hover:text-accent">
                      {kb.name}
                    </h2>
                    <p className="mt-1.5 line-clamp-2 min-h-[38px] text-xs leading-relaxed text-ink-secondary">
                      {kb.description || "暂未填写藏书简介，点击进入上传或查阅文档。"}
                    </p>
                  </div>

                  {/* Bottom Stats & Quick Actions */}
                  <div className="mt-4 pl-2">
                    {/* Subtle Fast-Path threshold bar */}
                    {!isEmpty && (
                      <div className="mb-3">
                        <div className="h-1 w-full overflow-hidden rounded-full bg-subtle">
                          <div
                            className={[
                              "h-full rounded-full transition-all",
                              isFastPath ? "bg-ok" : "bg-accent",
                            ].join(" ")}
                            style={{ width: `${Math.max(8, ratio)}%` }}
                          />
                        </div>
                      </div>
                    )}

                    <div className="flex items-center justify-between border-t border-line/80 pt-3 text-xs">
                      <div className="flex items-center gap-2.5 text-ink-muted">
                        <span className="inline-flex items-center gap-1 font-medium text-ink-secondary">
                          <FileText className="h-3.5 w-3.5 text-ink-muted" />
                          {kb.doc_count} 篇
                        </span>
                        <span>·</span>
                        <span>{formatChars(kb.total_chars)}</span>
                        <span className="hidden sm:inline">· {formatTime(kb.updated_at)}</span>
                      </div>

                      <div className="flex items-center gap-1.5">
                        {kb.doc_count > 0 && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.preventDefault();
                              e.stopPropagation();
                              navigate(`/chat?kb=${encodeURIComponent(kb.id)}`);
                            }}
                            className="inline-flex items-center gap-1 rounded-lg border border-accent-border bg-accent-soft/70 px-2.5 py-1 text-[11px] font-semibold text-accent transition hover:bg-accent hover:text-accent-fg"
                            title="以此知识库开启对话"
                          >
                            <MessageSquareText className="h-3 w-3" />
                            <span>去提问</span>
                          </button>
                        )}
                        <span className="inline-flex items-center text-ink-muted transition group-hover:translate-x-0.5 group-hover:text-accent">
                          <ArrowUpRight className="h-4 w-4" />
                        </span>
                      </div>
                    </div>
                  </div>
                </Link>
              );
            })}
          </div>
        )}
      </div>

      {/* Create / Edit Modal */}
      {modalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4 backdrop-blur-xs"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-md rounded-2xl border border-line bg-elevated p-6 shadow-float"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between">
              <h2 className="text-base font-bold text-ink">
                {editingKB ? "编辑知识库信息" : "新建知识库"}
              </h2>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="rounded-lg p-1 text-ink-muted hover:bg-subtle hover:text-ink"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form onSubmit={(e) => void handleSave(e)} className="space-y-4">
              <div>
                <label className="mb-1.5 block text-xs font-medium text-ink-secondary">
                  知识库名称 *
                </label>
                <input
                  type="text"
                  autoFocus
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：架构设计手札 / 公司差旅与人事制度"
                  className="w-full rounded-xl border border-line bg-surface px-3.5 py-2.5 text-sm text-ink outline-none transition focus:border-accent"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-ink-secondary">
                  主题简介
                </label>
                <textarea
                  rows={3}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="可选，记录这本知识库收录的内容范围"
                  className="w-full resize-none rounded-xl border border-line bg-surface px-3.5 py-2.5 text-sm text-ink outline-none transition focus:border-accent"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setModalOpen(false)}
                  className="rounded-xl border border-line px-4 py-2 text-xs font-medium text-ink-secondary hover:bg-subtle"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card hover:bg-accent-hover disabled:opacity-50"
                >
                  {saving ? "保存中..." : "保存"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Delete Confirm Modal */}
      {deletingKB && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4 backdrop-blur-xs"
          onClick={() => setDeletingKB(null)}
        >
          <div
            className="w-full max-w-sm rounded-2xl border border-line bg-elevated p-6 shadow-float"
            onClick={(e) => e.stopPropagation()}
          >
            <h3 className="text-base font-bold text-ink">确认删除这本知识库？</h3>
            <p className="mt-2 text-xs leading-relaxed text-ink-secondary">
              将永久移除「{deletingKB.name}」及其收录的 {deletingKB.doc_count} 篇文档与索引数据，不可撤销。
            </p>
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setDeletingKB(null)}
                className="rounded-xl border border-line px-4 py-2 text-xs font-medium text-ink-secondary hover:bg-subtle"
              >
                取消
              </button>
              <button
                type="button"
                onClick={() => void confirmDelete()}
                className="rounded-xl bg-danger px-4 py-2 text-xs font-semibold text-white hover:opacity-90"
              >
                确认删除
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
