"""Agentic RAG 迭代自检索服务（应用层）。

核心职责（优先级1：检索质量）：
  检索 → 模型自评相关性 → 不足则改写查询/补检 → 再检索 → 直到足够或达最大轮次。

设计要点：
  - 复用现有 ``retrieve_chat_context``（含 HyDE + rerank），不重写检索。
  - 各轮结果按内容去重累积，最终 answer 步骤使用累积后的 chunks。
  - 全部 LLM 调用失败安全降级（自评失败=停止；改写失败=回退原查询），
    绝不无限循环。
  - 纯编排胶水，可独立单测（eval/rewrite 逻辑在 core/llm/retrieval_agent）。
"""

from __future__ import annotations

import logging
from typing import Any

from core.chat.rag_flow import RagRetrievalRequest, retrieve_chat_context
from core.domain.agent.retrieval_loop import RetrievalEval, should_continue_retrieval
from core.llm.retrieval_agent import evaluate_retrieval, rewrite_query

logger = logging.getLogger(__name__)


async def run_agentic_retrieval(
    *,
    db: Any,
    query: str,
    active_kb_id: Any,
    route: str,
    initial_result,  # RagRetrievalResult：首轮检索（已在 chat_pipeline 完成）
    timings: dict,
    max_rounds: int = 3,
    eval_timeout: float = 20.0,
    rewrite_timeout: float = 20.0,
    budget_remaining: int = 5,
) -> tuple[list[dict], list[dict], list[dict]]:
    """迭代自检索，返回 (最终 chunks_data, citations, 评估日志)。

    首轮使用 ``initial_result``；若自评不足且未达轮次上限，则改写查询再次检索，
    跨轮按内容去重累积。评估日志写入返回，便于前端/可观测性追踪检索演进。
    """
    chunks: list[dict] = list(initial_result.chunks_data)
    citations: list[dict] = list(initial_result.citations)
    seen: set[str] = {_content_key(c) for c in chunks}
    eval_log: list[dict] = []
    current_query = query

    for round_idx in range(max_rounds):
        eval_result: RetrievalEval = await evaluate_retrieval(
            current_query, chunks, timeout=eval_timeout
        )
        eval_log.append({
            "round": round_idx,
            "query": current_query,
            "sufficient": eval_result.sufficient,
            "missing_aspects": eval_result.missing_aspects,
        })
        logger.info(
            "[agentic-rag] round=%d sufficient=%s query=%s",
            round_idx, eval_result.sufficient, current_query[:40],
        )
        if not should_continue_retrieval(round_idx, max_rounds, eval_result, budget_remaining):
            break

        # 需要继续：先尝试模型给的改写；若没给，则主动用缺失点改写一次
        next_queries = eval_result.next_queries(current_query)
        if next_queries == [current_query]:
            next_queries = await rewrite_query(current_query, eval_result, timeout=rewrite_timeout)
        new_query = next_queries[0]

        new_result = await retrieve_chat_context(
            db=db,
            request=RagRetrievalRequest(query=new_query, active_kb_id=active_kb_id, route=route),
        )
        for c in new_result.chunks_data:
            key = _content_key(c)
            if key not in seen:
                seen.add(key)
                chunks.append(c)
        citations.extend(new_result.citations)
        timings.update(new_result.timings)
        current_query = new_query

    timings["agentic_rag_rounds"] = len(eval_log)
    timings["agentic_rag_sufficient"] = eval_log[-1]["sufficient"] if eval_log else None
    return chunks, citations, eval_log


def _content_key(chunk: dict) -> str:
    return (chunk.get("content") or chunk.get("context_content") or "").strip()
