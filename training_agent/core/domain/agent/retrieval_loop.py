"""agentic RAG 检索循环纯逻辑（领域层，不依赖 LLM / IO）。

负责：
  - ``RetrievalEval`` 评估结果的解析（容错，解析失败安全降级）
  - 是否继续检索的纯决策策略（轮次 / 预算）

应用层负责调用 LLM 自评 / 改写，本模块只处理「解析 + 决策」，
保证可被独立单测、不触发任何网络调用。
"""

from __future__ import annotations

import json
import logging
from dataclasses import dataclass, field
from typing import Optional

logger = logging.getLogger(__name__)


@dataclass
class RetrievalEval:
    """一次检索相关性评估的结果。"""

    sufficient: bool
    missing_aspects: list[str] = field(default_factory=list)
    suggested_rewrite: Optional[str] = None

    @classmethod
    def from_raw(cls, raw: str, *, default_sufficient: bool = True) -> "RetrievalEval":
        """从 LLM 原始文本解析评估。

        设计原则：**解析失败一律安全降级为 ``sufficient=default_sufficient``**，
        避免因为 JSON 格式问题导致检索无限循环。
        """
        if not raw:
            return cls(sufficient=default_sufficient)
        text = raw.strip()
        # 容忍 ```json ... ``` 包裹
        if text.startswith("```"):
            text = text.strip("`")
            if text.lower().startswith("json"):
                text = text[4:]
            text = text.strip()
        try:
            data = json.loads(text)
        except (json.JSONDecodeError, ValueError):
            logger.warning("[agentic-rag] 评估 JSON 解析失败, 降级 sufficient=%s", default_sufficient)
            return cls(sufficient=default_sufficient)
        if not isinstance(data, dict):
            return cls(sufficient=default_sufficient)
        sufficient = bool(data.get("sufficient", default_sufficient))
        missing = data.get("missing_aspects") or []
        if not isinstance(missing, list):
            missing = [str(missing)]
        rewrite = data.get("suggested_rewrite") or None
        return cls(
            sufficient=sufficient,
            missing_aspects=[str(m) for m in missing],
            suggested_rewrite=rewrite,
        )

    def next_queries(self, original_query: str) -> list[str]:
        """基于评估给出下一轮要检索的查询列表（agentic 改写）。

        优先用 ``suggested_rewrite``；无则回退原查询（保证至少检索一次）。
        """
        if self.suggested_rewrite and self.suggested_rewrite.strip():
            return [self.suggested_rewrite.strip()]
        return [original_query]


def should_continue_retrieval(
    round_idx: int,
    max_rounds: int,
    eval_result: RetrievalEval,
    budget_remaining: int,
) -> bool:
    """纯决策：是否还要再检索一轮。

    终止条件（任一满足即停）：
      - 预算耗尽（``budget_remaining <= 0``）
      - 已达最大轮次（``round_idx`` 从 0 计，最后一轮索引 = ``max_rounds - 1``）
      - 评估为 sufficient
    """
    if budget_remaining <= 0:
        return False
    if round_idx >= max_rounds - 1:
        return False
    if eval_result.sufficient:
        return False
    return True
