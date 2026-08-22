import logging
import time
import uuid

from fastapi import APIRouter
from pydantic import BaseModel, Field

from api.deps import CurrentUser, DBSession
from api.schemas.common import Response
from core.exceptions import ValidationException
from core.permissions import require_visible_kb
from core.rag.retriever import Retriever

logger = logging.getLogger(__name__)

router = APIRouter()


class RetrievalTestRequest(BaseModel):
    query: str = Field(..., min_length=1, max_length=2000)
    top_k: int = Field(5, ge=1, le=20)
    threshold: float = Field(0.2, ge=0.0, le=1.0)
    use_rerank: bool = True


@router.post("/retrieval-test", response_model=Response[dict])
async def retrieval_test(
    kb_id: str,
    body: RetrievalTestRequest,
    db: DBSession,
    current_user: CurrentUser,
):
    """
    知识库召回测试接口 (MVP)

    注意:
    1. 不改 chat_pipeline, 不影响正式聊天 RAG 链路
    2. 调用 Retriever.search() 与 rag_flow.py 线上链路一致 (含查询时 HyDE)
    3. 不落库, 不接 LLM 生成回答
    """
    # 权限: 知识库可见性校验 (只读权限即可)
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))

    if not body.query.strip():
        raise ValidationException("query 不能为空")

    overall_t0 = time.time()
    trace_id = uuid.uuid4().hex[:12]
    timings: dict[str, object] = {
        "trace_id": trace_id,
        "embedding_ms": 0,
        "retrieval_ms": 0,
        "hyde_ms": 0,
        "hyde_status": "skipped",
        "vector_sql_ms": 0,
        "bm25_ms": 0,
        "rrf_ms": 0,
        "rerank_ms": 0,
        "retrieval_total_ms": 0,
        "rerank_decision": "off",
        "rerank_reason": "not_evaluated",
        # Phase 4 上下文扩展观测
        "context_expand_ms": 0,
        "context_group_count_after_merge": 0,
        "parent_context_hit_count": 0,
        "adjacent_chunk_count": 0,
        "context_duplicate_removed_count": 0,
        "context_truncated_count": 0,
        "context_total_chars": 0,
    }

    # 1. 检索 (走 search(): 与 rag_flow.py 线上链路一致, 包含查询时 HyDE)
    #    Retriever.search() 内部负责向量化 + (可选)HyDE + 混合检索 + 重排 + 上下文扩展,
    #    不再在前置单独向量化,避免双重 embedding 调用且确保测试台与线上完全对齐。
    try:
        t0 = time.time()
        retriever = Retriever(db)
        search_result = await retriever.search(
            query_text=body.query.strip(),
            kb_id=str(kb.id),
            top_k=body.top_k,
            threshold=body.threshold,
            use_hyde=True,  # 与 rag_flow.search 默认保持一致
            use_rerank=body.use_rerank,
            return_timings=True,
        )
        timings["retrieval_ms"] = int((time.time() - t0) * 1000)

        if isinstance(search_result, tuple):
            results, retrieval_timings = search_result
        else:
            results, retrieval_timings = search_result, {}

        # 合并 Retriever 返回的 timings
        if isinstance(retrieval_timings, dict):
            for key in (
                "embedding_ms",
                "hyde_ms",
                "hyde_status",
                "vector_sql_ms",
                "bm25_ms",
                "rrf_ms",
                "rerank_ms",
                "retrieval_total_ms",
                "rerank_decision",
                "rerank_reason",
                "context_expand_ms",
                "context_group_count_after_merge",
                "parent_context_hit_count",
                "adjacent_chunk_count",
                "context_duplicate_removed_count",
                "context_truncated_count",
                "context_total_chars",
            ):
                if key in retrieval_timings:
                    timings[key] = retrieval_timings[key]
    except Exception as exc:
        logger.exception(f"[RetrievalTest] search failed: kb_id={kb_id} trace_id={trace_id}")
        raise ValidationException(f"检索失败: {str(exc)}")

    # 2. 构造 items
    items = []
    for idx, chunk in enumerate(results, start=1):
        items.append({
            "chunk_id": getattr(chunk, "chunk_id", None),
            "document_id": getattr(chunk, "document_id", None),
            "document_title": getattr(chunk, "document_title", ""),
            "content": getattr(chunk, "content", ""),
            # score 兼容旧字段, 恒等于 final_score
            "score": float(getattr(chunk, "score", 0.0)),
            "score_type": getattr(chunk, "score_type", "rrf"),
            "score_breakdown": {
                "vector_distance": getattr(chunk, "vector_distance", None),
                "vector_score": getattr(chunk, "vector_score", None),
                "vector_rank": getattr(chunk, "vector_rank", None),
                "bm25_score": getattr(chunk, "bm25_score", None),
                "bm25_rank": getattr(chunk, "bm25_rank", None),
                "rrf_score": getattr(chunk, "rrf_score", None),
                "rrf_rank": getattr(chunk, "rrf_rank", None),
                "rerank_score": getattr(chunk, "rerank_score", None),
                "rerank_rank": getattr(chunk, "rerank_rank", None),
            },
            # 双路召回来源: ["vector"] / ["bm25"] / ["vector", "bm25"]
            "matched_channels": list(getattr(chunk, "matched_channels", []) or []),
            "matched_terms": list(getattr(chunk, "matched_terms", []) or []),
            "rank": getattr(chunk, "final_rank", idx) or idx,
            "metadata": getattr(chunk, "metadata", {}) or {},
            # Phase 4 上下文扩展(引用仍定位 child, 可折叠预览扩展上下文)
            "context_content": getattr(chunk, "context_content", None),
            "context_group_id": getattr(chunk, "context_group_id", None),
            "parent_context_id": getattr(chunk, "parent_context_id", None),
            "context_chunk_ids": list(getattr(chunk, "context_chunk_ids", []) or []),
            "adjacent_before_ids": list(getattr(chunk, "adjacent_before_ids", []) or []),
            "adjacent_after_ids": list(getattr(chunk, "adjacent_after_ids", []) or []),
            "context_source": getattr(chunk, "context_source", None),
            "context_char_count": getattr(chunk, "context_char_count", None),
            "context_truncated": getattr(chunk, "context_truncated", None),
        })

    total_ms = int((time.time() - overall_t0) * 1000)
    timings["total_ms"] = total_ms

    return Response(data={
        "query": body.query.strip(),
        "kb_id": str(kb.id),
        "items": items,
        "trace_id": trace_id,
        "timings": timings,
    })
