"""agentic RAG 的 LLM 调用（基础设施层）：相关性自评 + 查询改写。

调用失败一律安全降级：**绝不抛异常、绝不导致无限循环**。
自评失败 → 视为 sufficient（停止检索）；改写失败 → 回退原查询。
"""

from __future__ import annotations

import asyncio
import json
import logging
from typing import Optional

from core.domain.agent.retrieval_loop import RetrievalEval
from core.llm.factory import get_llm_client
from core.prompts.agentic_rag import (
    QUERY_REWRITE_SYSTEM_PROMPT,
    QUERY_REWRITE_USER_PROMPT,
    RETRIEVAL_EVAL_SYSTEM_PROMPT,
    RETRIEVAL_EVAL_USER_PROMPT,
)

logger = logging.getLogger(__name__)

_EVAL_MAX_CHUNKS = 5


def _strip_code_fence(text: str) -> str:
    """去掉 LLM 可能返回的 ```json ... ``` 包裹。"""
    text = (text or "").strip()
    if text.startswith("```"):
        text = text.strip("`")
        if text.lower().startswith("json"):
            text = text[4:]
        text = text.strip()
    return text


async def evaluate_retrieval(
    query: str,
    chunks: list[dict],
    *,
    timeout: float = 20.0,
) -> RetrievalEval:
    """评估已检索片段是否足以回答用户问题。

    - 无片段 → 直接 insufficient（触发改写/补检）。
    - LLM 失败 → 降级 ``sufficient=True``（停止检索，避免死循环）。
    """
    if not chunks:
        return RetrievalEval(sufficient=False, missing_aspects=["未检索到任何相关片段"])
    chunks_text = "\n---\n".join(
        f"[{i + 1}] {(c.get('content') or c.get('context_content') or '')[:400]}"
        for i, c in enumerate(chunks[:_EVAL_MAX_CHUNKS])
    )
    llm = get_llm_client("chat", timeout=timeout)
    messages = [
        {"role": "system", "content": RETRIEVAL_EVAL_SYSTEM_PROMPT},
        {
            "role": "user",
            "content": RETRIEVAL_EVAL_USER_PROMPT.format(
                query=query, max_chunks=_EVAL_MAX_CHUNKS, chunks=chunks_text
            ),
        },
    ]
    try:
        resp = await asyncio.to_thread(llm.chat, messages)
        return RetrievalEval.from_raw(resp or "", default_sufficient=True)
    except Exception as e:  # noqa: BLE001 - 安全降级
        logger.warning("[agentic-rag] 自评 LLM 失败, 降级 sufficient=True: %s", e)
        return RetrievalEval(sufficient=True)


async def rewrite_query(
    query: str,
    eval_result: RetrievalEval,
    *,
    timeout: float = 20.0,
    max_queries: int = 3,
) -> list[str]:
    """基于评估反馈生成下一轮查询列表；失败 → 回退原查询。"""
    feedback = "; ".join(eval_result.missing_aspects) or (eval_result.suggested_rewrite or "")
    llm = get_llm_client("chat", timeout=timeout)
    messages = [
        {"role": "system", "content": QUERY_REWRITE_SYSTEM_PROMPT},
        {
            "role": "user",
            "content": QUERY_REWRITE_USER_PROMPT.format(query=query, feedback=feedback),
        },
    ]
    try:
        resp = await asyncio.to_thread(llm.chat, messages)
        data = json.loads(_strip_code_fence(resp or ""))
        queries = data.get("queries") or []
        if isinstance(queries, str):
            queries = [queries]
        queries = [str(q).strip() for q in queries if str(q).strip()]
        if queries:
            return queries[:max_queries]
    except Exception as e:  # noqa: BLE001
        logger.warning("[agentic-rag] 改写 LLM 失败, 回退原查询: %s", e)
    return [query]


async def agentic_retrieve(
    query: str,
    chunks: list[dict],
    *,
    eval_timeout: float = 20.0,
    rewrite_timeout: float = 20.0,
    max_rounds: int = 3,
    budget_remaining: int = 5,
) -> tuple[list[dict], RetrievalEval, int]:
    """单轮「自评 + 必要时改写」辅助：给定当前 query 与 chunks，返回
    (下一轮查询列表, 本轮评估, 是否应继续)。

    纯编排胶水，供 execution_loop 在检索循环里调用；不负责真正发检索请求。
    """
    eval_result = await evaluate_retrieval(query, chunks, timeout=eval_timeout)
    next_queries = eval_result.next_queries(query)
    if not eval_result.sufficient and next_queries == [query]:
        # 模型没给改写建议，主动用缺失点改写一次
        next_queries = await rewrite_query(query, eval_result, timeout=rewrite_timeout)
    continue_ = should_continue_retrieval(0, max_rounds, eval_result, budget_remaining)
    return next_queries, eval_result, continue_
