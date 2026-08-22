"""引用可核验 - 后校验纯函数。

职责:
  - 扫描 LLM 回答文本, 抽取所有 [Sn] 编号
  - 与 citations 里声明的 marker 对齐, 过滤未引用的 citations
  - 检测幻觉编号 (回答里出现但 citations 不存在的 marker)
  - 输出结构化 audit 结果, 供 completion_flow 写入 agent_payload

不负责:
  - SSE 输出
  - LLM 调用
  - AgentRun / AgentStep 持久化

调用方: completion_flow.complete_chat_response (在构造 agent_payload 前调用一次)。
"""
from __future__ import annotations

import re
from dataclasses import dataclass, field

# 匹配 [Sn] 或 [S123] (允许前导空格, 与中文混排兼容)
_MARKER_RE = re.compile(r"\[S(\d{1,3})\]")


@dataclass
class CitationAuditResult:
    """引用审计结果。

    Attributes:
        declared_markers: citations 中所有声明的 marker 集合, e.g. {"S1", "S2", ...}
        used_markers: LLM 回答中实际出现的 marker 集合
        hallucinated_markers: 回答中出现但未声明的 marker (LLM 幻觉)
        unused_markers: 已声明但未被回答引用的 marker
        unused_citations: 未被引用的 citation 索引列表 (按传入顺序, 0-based)
        grounded: 全部声明 marker 都出现在回答中, 且无幻觉 → True
    """
    declared_markers: set[str] = field(default_factory=set)
    used_markers: set[str] = field(default_factory=set)
    hallucinated_markers: set[str] = field(default_factory=set)
    unused_markers: set[str] = field(default_factory=set)
    unused_citations: list[int] = field(default_factory=list)
    grounded: bool = True

    def to_dict(self) -> dict:
        return {
            "declared_markers": sorted(self.declared_markers),
            "used_markers": sorted(self.used_markers),
            "hallucinated_markers": sorted(self.hallucinated_markers),
            "unused_markers": sorted(self.unused_markers),
            "unused_citations_count": len(self.unused_citations),
            "grounded": self.grounded,
        }


def audit_citations(
    content: str,
    citations: list[dict],
) -> CitationAuditResult:
    """对 LLM 回答做引用审计。

    Args:
        content: LLM 生成的完整回答文本
        citations: rag_flow 输出的引用列表, 每条应含 marker 字段

    Returns:
        CitationAuditResult; 调用方读 .to_dict() 写入 agent_payload 与 timings。
    """
    result = CitationAuditResult()

    # 1. 收集声明的 marker
    declared: dict[str, int] = {}  # marker -> citations index
    for idx, c in enumerate(citations or []):
        if not isinstance(c, dict):
            continue
        m = c.get("marker")
        if isinstance(m, str) and m.startswith("S") and m[1:].isdigit():
            declared[m] = idx
    result.declared_markers = set(declared.keys())

    # 2. 提取回答中实际出现的 marker 编号
    if isinstance(content, str):
        for m in _MARKER_RE.findall(content):
            result.used_markers.add(f"S{m}")

    # 3. 计算差异
    result.hallucinated_markers = result.used_markers - result.declared_markers
    result.unused_markers = result.declared_markers - result.used_markers
    result.unused_citations = [i for m, i in declared.items() if m in result.unused_markers]

    # 4. grounded 定义: 有引用且未被引用数==0 且无幻觉
    #    (空引用列表视为 ungrounded = False)
    if not result.declared_markers:
        result.grounded = False
    else:
        result.grounded = (
            not result.hallucinated_markers and not result.unused_citations
        )
    return result