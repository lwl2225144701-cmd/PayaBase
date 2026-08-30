#!/usr/bin/env python3
"""强制全量重索引所有 ready 状态文档 (2026-08-30 配合 hybrid semantic chunker)。

背景:
  切换到新切分策略 (hybrid semantic chunker) 后, 旧 chunk 仍按老策略 (500 字符
  / RecursiveCharacterTextSplitter) 生成。需要逐个重索引文档, 让所有 chunk
  按新策略重新切分。

  index_document_task 在入库前会先 DELETE 该文档旧 chunk, 重索引是幂等替换,
  不会新旧 chunk 并存。

用法:
  cd training_agent
  .venv/bin/python scripts/reindex_all_docs.py [--dry-run] [--kb-id <UUID>]

依赖:
  .env 中的 DATABASE_URL 与 CELERY_BROKER_URL。
  celery-worker 必须用最新代码 (含 hybrid semantic chunker) 重建。
"""
import argparse
import asyncio
import os
import sys

from dotenv import load_dotenv

load_dotenv()

# 让脚本能 import 项目模块与 celery 任务
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


async def find_docs_to_reindex(kb_id: str | None = None) -> list:
    """返回所有 ready 状态的文档 (按知识库可选过滤)。"""
    from sqlalchemy import select
    from sqlalchemy.ext.asyncio import AsyncSession
    from core.config import settings
    from models.db import async_session
    from models.tables import Document

    async with async_session() as session:
        stmt = select(Document.id, Document.title, Document.knowledge_base_id, Document.status).where(
            Document.status == "ready"
        )
        if kb_id:
            stmt = stmt.where(Document.knowledge_base_id == kb_id)
        stmt = stmt.order_by(Document.title)

        result = await session.execute(stmt)
        rows = []
        for row in result.mappings().all():
            rows.append({
                "id": row["id"],
                "title": row["title"],
                "knowledge_base_id": row["knowledge_base_id"],
                "status": row["status"],
            })

    return rows


async def main():
    parser = argparse.ArgumentParser(description="强制全量重索引文档 (hybrid semantic chunker)")
    parser.add_argument("--dry-run", action="store_true", help="只列出文档, 不投递 Celery 任务")
    parser.add_argument("--kb-id", type=str, help="只重索引指定知识库")
    args = parser.parse_args()

    print("[reindex_all_docs] 正在扫描 ready 状态文档...")
    rows = await find_docs_to_reindex(args.kb_id)
    print(f"[reindex_all_docs] 找到 {len(rows)} 个文档")

    if not rows:
        print("[reindex_all_docs] 没有需要重索引的文档, 退出")
        return

    if args.dry_run:
        print("\n[dry-run] 文档列表:")
        for r in rows:
            print(f"  - {r['title'][:60]:<60}  doc_id={r['id']}")
        print(f"\n[reindex_all_docs] DRY RUN 完毕, 共 {len(rows)} 个文档待重索引")
        return

    # 投递 Celery 任务
    from core.tasks.indexing import index_document_task

    print("\n[reindex_all_docs] 开始投递 Celery 任务...")
    success = 0
    failed = 0
    for r in rows:
        try:
            # index_document_task(self, document_id) 签名只接 document_id
            index_document_task.delay(str(r["id"]))
            success += 1
            print(f"  ✓ {r['title'][:50]:<50}")
        except Exception as e:
            failed += 1
            print(f"  ✗ {r['title'][:50]:<50}  error={e}")

    print(f"\n[reindex_all_docs] 投递完成: 成功 {success}, 失败 {failed}")
    print("[reindex_all_docs] 重索引是异步的, 请监控 celery worker 日志确认")


if __name__ == "__main__":
    asyncio.run(main())
