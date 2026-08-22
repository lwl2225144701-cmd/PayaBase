"""Context building for chat responses."""

import logging

from core.config import settings

logger = logging.getLogger(__name__)


def build_context_from_chunks(chunks_data: list[dict], limit: int = 5) -> str:
    """Build a readable context string from retrieved chunks.

    Phase 4: 若 chunk 含 context_content(去重后的父块/相邻扩展上下文),
    则按 settings.context_max_chars_per_result (默认 40000) 每组输出,
    组数上限保持 20(原硬编码经验值,与 settings 解耦,避免误改总字符预算);
    否则保持第三阶段每块 700 字符截断的旧行为。

    后续若需把"组数"也变成配置项, 可在 config.py 新增 context_max_groups 字段,
    并将下方 20 改为读 settings.context_max_groups; 当前为最小侵入式改动。
    """
    context_parts = []
    has_context = any("context_content" in c for c in chunks_data)
    per_chunk = settings.context_max_chars_per_result if has_context else 700
    eff_limit = 20 if has_context else limit
    for i, chunk in enumerate(chunks_data[:eff_limit], 1):
        content_text = chunk.get("context_content") or chunk["content"]
        content_text = content_text[:per_chunk]
        source = chunk.get("source", "未知来源")
        context_parts.append(f"【{i}】[{source}]\n{content_text}")
    return "\n\n".join(context_parts)


def infer_primary_source_label(
    chunks_data: list[dict],
    has_attachments: bool,
) -> str:
    """Infer the primary source label for the response."""
    if has_attachments:
        return "用户上传附件"
    if not chunks_data:
        return "无资料"
    return chunks_data[0].get("source", "知识库文档")


def build_material_text(
    all_attachments: list[tuple[str, str]],
    chunks_data: list[dict],
) -> tuple[str, str]:
    """Assemble material text from attachments and chunks.

    Returns:
        (material_text, source_hint)
    """
    material_parts = []
    if all_attachments:
        for fname, fcontent in all_attachments:
            material_parts.append(f"[用户上传附件:{fname}]\n{fcontent[:4000]}")
    if chunks_data:
        material_parts.append(build_context_from_chunks(chunks_data))
    material_text = "\n\n".join(material_parts)
    source_hint = infer_primary_source_label(chunks_data, bool(all_attachments))
    return material_text, source_hint
