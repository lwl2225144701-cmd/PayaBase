"""回填存量文档的预览全文到 MinIO（方案 B: parsed/{doc_id}.md）。

背景:
    预览接口优先直读 MinIO parsed/{doc_id}.md（索引时双导出落存）。
    该方案上线前已索引的存量文档没有这个对象, 首次预览仍走
    "Redis 缓存 → docling 现场解析(25-30s)"旧路径。
    本脚本为存量 pdf/docx 文档批量补齐, 跑一次后所有文档预览秒开。

用法:
    cd training_agent
    python scripts/backfill_preview_markdown.py                 # 全部 ready 的 pdf/docx
    python scripts/backfill_preview_markdown.py --kb-id <uuid>  # 只回填指定知识库
    python scripts/backfill_preview_markdown.py --limit 5       # 限量试跑
    python scripts/backfill_preview_markdown.py --dry-run       # 只统计不执行

依赖:
    docling 服务端需已重建(支持 both 双导出); 未重建时自动降级单模式,
    落存的是 placeholder 版全文(无内嵌图片, 结构/表格仍完整)。
"""
from __future__ import annotations

import argparse
import io
import sys
import time

from sqlalchemy import text

sys.path.insert(0, ".")

from core.config import settings  # noqa: E402
from core.infrastructure.db.sync_session import get_sync_session  # noqa: E402
from core.infrastructure.minio.client import get_minio_client  # noqa: E402

PREVIEW_SUFFIXES = ("pdf", "docx")


def list_target_docs(kb_id: str | None, limit: int | None) -> list[dict]:
    sql = """
        SELECT d.id::text AS id, d.title, d.file_path, d.file_type, d.knowledge_base_id::text AS kb_id
        FROM documents d
        WHERE d.status = 'ready'
          AND lower(d.file_type) = ANY(:suffixes)
    """
    params: dict = {"suffixes": list(PREVIEW_SUFFIXES)}
    if kb_id:
        sql += " AND d.knowledge_base_id::text = :kb_id"
        params["kb_id"] = kb_id
    sql += " ORDER BY d.created_at DESC"
    if limit:
        sql += " LIMIT :limit"
        params["limit"] = limit
    with get_sync_session() as db:
        rows = db.execute(text(sql), params).mappings().all()
    return [dict(r) for r in rows]


def has_stored_preview(doc_id: str) -> bool:
    try:
        get_minio_client().stat_object(settings.minio_bucket, f"parsed/{doc_id}.md")
        return True
    except Exception:
        return False


def backfill_one(doc: dict, minio_client) -> tuple[str, int]:
    """下载原文 → 双导出解析 → 落存。返回 (状态, 全文字节数)。"""
    from core.application.document_parsing import get_document_parser

    parser = get_document_parser()
    if parser is None:
        return "docling 未配置", 0

    resp = minio_client.get_object(settings.minio_bucket, doc["file_path"])
    try:
        file_data = resp.read()
    finally:
        resp.close()
        resp.release_conn()

    filename = f"{doc['id'][:8]}.{doc['file_type']}"
    parse_dual = getattr(parser, "parse_dual", None)
    if parse_dual is not None:
        _placeholder_md, embedded_md = parse_dual(filename, file_data)
    else:
        embedded_md = parser.parse(filename, file_data, image_export_mode="embedded").content
    if not embedded_md or not embedded_md.strip():
        return "解析为空", 0

    data = embedded_md.encode("utf-8")
    minio_client.put_object(
        settings.minio_bucket,
        f"parsed/{doc['id']}.md",
        io.BytesIO(data),
        len(data),
        content_type="text/markdown; charset=utf-8",
    )
    return "ok", len(data)


def main() -> None:
    argp = argparse.ArgumentParser(description="回填存量文档预览全文到 MinIO")
    argp.add_argument("--kb-id", default=None, help="只回填指定知识库")
    argp.add_argument("--limit", type=int, default=None, help="限量处理(试跑)")
    argp.add_argument("--dry-run", action="store_true", help="只统计不执行")
    args = argp.parse_args()

    docs = list_target_docs(args.kb_id, args.limit)
    todo = [d for d in docs if not has_stored_preview(d["id"])]
    print(f"目标文档(pdf/docx, ready): {len(docs)} 个, 其中缺预览全文需回填: {len(todo)} 个")
    if args.dry_run:
        for d in todo:
            print(f"  [dry-run] {d['id']}  {d['title'][:40]}")
        return

    minio_client = get_minio_client()
    ok = skip = fail = 0
    t0 = time.time()
    for i, d in enumerate(todo, 1):
        try:
            status, size = backfill_one(d, minio_client)
        except Exception as e:  # noqa: BLE001
            status, size = f"失败: {type(e).__name__}: {str(e)[:120]}", 0
        if status == "ok":
            ok += 1
            print(f"[{i}/{len(todo)}] ok  {size:>8}B  {d['title'][:40]}")
        else:
            fail += 1
            print(f"[{i}/{len(todo)}] {status}  {d['title'][:40]}")
    print(f"\n完成: ok={ok} fail={fail} 耗时={time.time() - t0:.0f}s")
    if fail:
        sys.exit(1)


if __name__ == "__main__":
    main()
