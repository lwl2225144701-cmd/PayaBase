import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Database, FileText, Pencil, Plus, Trash2, X, Zap } from "lucide-react";
import { api } from "@/lib/api";
import { formatChars, formatTime } from "@/lib/format";
import type { KnowledgeBase } from "@/types";
import { useToast } from "@/components/Toast";

export function KBListPage() {
  const { toast } = useToast();
  const [kbs, setKBs] = useState<KnowledgeBase[]>([]);
  const [loading, setLoading] = useState(true);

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
        toast("知识库已更新", "success");
      } else {
        const created = await api.createKB({
          name: name.trim(),
          description: description.trim(),
        });
        setKBs((prev) => [created, ...prev]);
        toast("知识库创建成功", "success");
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
      toast(`已删除知识库「${deletingKB.name}」`, "success");
      setDeletingKB(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center justify-between border-b border-slate-200/80 px-6 py-4">
        <div>
          <h1 className="text-lg font-semibold text-slate-900">知识库</h1>
          <p className="text-xs text-slate-500">
            上传 Markdown / TXT / DOCX / PDF 毫秒级建索引，即传即搜，零后台队列等待
          </p>
        </div>
        <button
          type="button"
          onClick={openCreate}
          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700"
        >
          <Plus className="h-4 w-4" />
          <span>新建知识库</span>
        </button>
      </header>

      <div className="scrollbar-thin flex-1 overflow-y-auto p-6">
        {loading ? (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {[1, 2, 3].map((n) => (
              <div key={n} className="h-36 animate-pulse rounded-xl border border-slate-200 bg-slate-100/70" />
            ))}
          </div>
        ) : kbs.length === 0 ? (
          <div className="mx-auto mt-16 flex max-w-md flex-col items-center rounded-2xl border border-dashed border-slate-300 bg-slate-50/60 p-10 text-center">
            <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-xl bg-indigo-50 text-indigo-600">
              <Database className="h-6 w-6" />
            </div>
            <div className="text-base font-semibold text-slate-900">还没有知识库</div>
            <p className="mt-1 text-xs leading-relaxed text-slate-500">
              新建一个知识库，把常用制度文档、技术笔记或项目资料拖进去，即可开始毫秒检索与问答。
            </p>
            <button
              type="button"
              onClick={openCreate}
              className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-700"
            >
              <Plus className="h-4 w-4" />
              <span>创建第一个知识库</span>
            </button>
          </div>
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {kbs.map((kb) => {
              const isFastPath = kb.total_chars > 0 && kb.total_chars < 8000;
              return (
                <Link
                  key={kb.id}
                  to={`/kb/${kb.id}`}
                  className="group flex flex-col justify-between rounded-xl border border-slate-200/90 bg-white p-5 shadow-xs transition hover:-translate-y-0.5 hover:border-indigo-300 hover:shadow-md"
                >
                  <div>
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-center gap-2.5">
                        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-indigo-50 text-indigo-600">
                          <Database className="h-4 w-4" />
                        </div>
                        <h2 className="line-clamp-1 text-base font-semibold text-slate-900 group-hover:text-indigo-700">
                          {kb.name}
                        </h2>
                      </div>
                      <div className="flex items-center gap-1 opacity-0 transition group-hover:opacity-100">
                        <button
                          type="button"
                          onClick={(e) => openEdit(kb, e)}
                          className="rounded p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                          title="编辑"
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
                          className="rounded p-1 text-slate-400 hover:bg-red-50 hover:text-red-600"
                          title="删除"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>

                    <p className="mt-2.5 line-clamp-2 min-h-[36px] text-xs leading-relaxed text-slate-500">
                      {kb.description || "暂无简介"}
                    </p>
                  </div>

                  <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-3 text-xs text-slate-500">
                    <div className="flex items-center gap-3">
                      <span className="inline-flex items-center gap-1">
                        <FileText className="h-3.5 w-3.5 text-slate-400" />
                        {kb.doc_count} 篇
                      </span>
                      <span>{formatChars(kb.total_chars)}</span>
                      {isFastPath && (
                        <span
                          className="inline-flex items-center gap-0.5 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700"
                          title="总字数小于 8000，对话自动走 Fast Path 全量直注"
                        >
                          <Zap className="h-2.5 w-2.5" />
                          Fast Path
                        </span>
                      )}
                    </div>
                    <span className="text-[11px] text-slate-400">{formatTime(kb.updated_at)}</span>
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
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-xs"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-md rounded-xl border border-slate-200 bg-white p-5 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between">
              <h2 className="text-base font-semibold text-slate-900">
                {editingKB ? "编辑知识库" : "新建知识库"}
              </h2>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="rounded p-1 text-slate-400 hover:bg-slate-100"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form onSubmit={(e) => void handleSave(e)} className="space-y-4">
              <div>
                <label className="mb-1 block text-xs font-medium text-slate-700">名称 *</label>
                <input
                  type="text"
                  autoFocus
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：个人技术笔记 / 财务与行政制度"
                  className="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm outline-none focus:border-indigo-400 focus:ring-2 focus:ring-indigo-100"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-slate-700">简介</label>
                <textarea
                  rows={3}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="可选，描述这个知识库存放的资料主题"
                  className="w-full resize-none rounded-lg border border-slate-200 px-3 py-2 text-sm outline-none focus:border-indigo-400 focus:ring-2 focus:ring-indigo-100"
                />
              </div>
              <div className="flex justify-end gap-2 pt-1">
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
            </form>
          </div>
        </div>
      )}

      {/* Delete Confirm Modal */}
      {deletingKB && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-xs"
          onClick={() => setDeletingKB(null)}
        >
          <div
            className="w-full max-w-sm rounded-xl border border-slate-200 bg-white p-5 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <h3 className="text-base font-semibold text-slate-900">确认删除知识库？</h3>
            <p className="mt-2 text-xs leading-relaxed text-slate-500">
              将永久删除「{deletingKB.name}」及其包含的 {deletingKB.doc_count} 篇文档和本地原件，无法恢复。
            </p>
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setDeletingKB(null)}
                className="rounded-lg border border-slate-200 px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                取消
              </button>
              <button
                type="button"
                onClick={() => void confirmDelete()}
                className="rounded-lg bg-red-600 px-4 py-2 text-xs font-medium text-white hover:bg-red-700"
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
