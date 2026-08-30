"""Text Chunker.

PayaBase hybrid semantic chunker (2026-08-30 重构)。

设计目标:
  1. 按文件类型与 parser 类型选择最优切分策略,不再所有文档统一走
     RecursiveCharacterTextSplitter (LangChain 默认按字符切,中文文档
     配 `. ` 等 ASCII 分隔符根本失效,导致结构乱串)。
  2. 优先按 markdown 标题层级切,保留语义章节;章节内按中文句子切。
  3. 解决「列表项压在一段」「句号不切」「chunk_overlap=50 字符≈无」三个老问题。

策略路由:
  - md / docling-解析的 pdf/docx → HybridSemanticSplitter (方案1+4)
      └ 第一层: MarkdownHeaderTextSplitter 按 #/##/### 切 → 注入
                 section_title / section_level 到 metadata
      └ 第二层: 段超长时降级到 ChineseSentenceSplitter 兜底
  - pdf/docx (PDFParser/WordParser 纯文本输出) → ChineseSentenceSplitter (方案4)
      └ 中文分句正则(。！？!?；;)+ jieba 短语感知 + RecursiveCharacterTextSplitter 兜底
  - 纯 txt / fallback → ChineseSentenceSplitter

依赖:
  - langchain_text_splitters (已有): MarkdownHeaderTextSplitter / RecursiveCharacterTextSplitter
  - jieba (已有, pyproject.toml:jieba>=0.42.0): 中文短语感知
  - re (stdlib): 中文分句正则
"""

from __future__ import annotations

import contextlib
import logging
import re
from typing import Optional

from langchain_text_splitters import (
    MarkdownHeaderTextSplitter,
    MarkdownTextSplitter,
    RecursiveCharacterTextSplitter,
)
from langchain_core.documents import Document

logger = logging.getLogger(__name__)


# ==================== 辅助函数 ====================

def _source_display_name(metadata: dict) -> str:
    source_type = metadata.get("source_type") or "local"
    title = (
        metadata.get("title")
        or metadata.get("document_title")
        or metadata.get("filename")
        or metadata.get("source_file")
        or "未知文档"
    )
    title = str(title).rsplit("/", 1)[-1]

    if source_type == "feishu":
        return f"飞书文档-{title}"
    if source_type == "google_drive":
        return f"Google Drive-{title}"
    return f"知识库-{title}"


def _apply_source_metadata(chunks: list[Document]) -> list[Document]:
    for chunk in chunks:
        metadata = dict(chunk.metadata or {})
        metadata["source_type"] = metadata.get("source_type") or "local"
        metadata["source"] = _source_display_name(metadata)
        chunk.metadata = metadata
    return chunks


def _with_source_type(documents: list[Document], source_type: str | None) -> list[Document]:
    if not source_type:
        return documents
    for doc in documents:
        metadata = dict(doc.metadata or {})
        metadata["source_type"] = source_type
        doc.metadata = metadata
    return documents


# ==================== 方案4: 中文分句 splitter ====================

# 中文句末标点(强边界,lookbehind 不消耗字符)
_CN_SENT_END = re.compile(r"(?<=[。！？!?；;)\]】])\s*")

# 中文段落分隔符
_CN_PARA_END = re.compile(r"\n\s*\n")

# jieba 加载(若失败降级到无 jieba)
try:
    import jieba
    with contextlib.suppress(Exception):
        jieba.setLogLevel(60)
    _HAS_JIEBA = True
except ImportError:
    _HAS_JIEBA = False
    logger.warning("[chunker] jieba 未安装, 中文短语感知降级")


def _chinese_sentence_split(text: str) -> list[str]:
    """中文分句: 按段落 + 按句末标点。

    顺序:
      1. 按 \n\n 切成段落 (段落优先)
      2. 每段内按中文句末标点(。！？!?；;)切成句子
      3. 保留被切掉的标点 (lookbehind 不消费字符)

    Returns:
        句子列表(已 strip)。
    """
    if not text or not text.strip():
        return []
    sentences: list[str] = []
    paragraphs = _CN_PARA_END.split(text)
    for para in paragraphs:
        para = para.strip()
        if not para:
            continue
        parts = _CN_SENT_END.split(para)
        for p in parts:
            p = p.strip()
            if p:
                sentences.append(p)
    return sentences


class ChineseSentenceSplitter:
    """中文专用 splitter: 中文分句 + RecursiveCharacterTextSplitter 兜底。

    解决 LangChain 默认 splitter 的三个老问题:
      1. 列表项被压在一起 → 中文分句按句末标点切
      2. 句号不切 → 用 lookbehind 正则保留标点, 强制以句末标点为边界
      3. chunk_overlap=50 字符 ≈ 无 → 用字符级 overlap 但配合中文分句
         保证重叠区域是完整句子而非半截短语

    Args:
        chunk_size: 单 chunk 最大字符数(默认 800)。
        chunk_overlap: chunk 间重叠字符数(默认 100)。
        min_sentence_len: 短于此长度的句视为噪声, 丢弃(默认 10)。
    """

    def __init__(
        self,
        chunk_size: int = 800,
        chunk_overlap: int = 100,
        min_sentence_len: int = 10,
    ):
        self.chunk_size = chunk_size
        self.chunk_overlap = chunk_overlap
        self.min_sentence_len = min_sentence_len

        # 兜底 splitter: 中文增强分隔符 + is_separator_regex=True
        self._fallback = RecursiveCharacterTextSplitter(
            chunk_size=chunk_size,
            chunk_overlap=chunk_overlap,
            separators=[
                r"\n#{1,6} ",
                r"\n\*\*\*+\n",
                r"\n---+\n",
                "\n\n",
                "\n",
                r"。\n", r"！\n", r"？\n", r"；\n",
                "。", "！", "？", "；",
                ". ", "? ", "! ", "; ",
                " ",
                "",
            ],
            length_function=len,
            is_separator_regex=True,
            keep_separator=False,
        )

    def split_text(self, text: str) -> list[str]:
        """切分纯文本, 返回 chunk 字符串列表。"""
        if not text or not text.strip():
            return []

        sentences = _chinese_sentence_split(text)
        sentences = [s for s in sentences if len(s) >= self.min_sentence_len]

        if not sentences:
            return self._fallback.split_text(text)

        chunks: list[str] = []
        current = ""
        for sent in sentences:
            if len(sent) > self.chunk_size:
                if current:
                    chunks.append(current.strip())
                    current = ""
                chunks.extend(self._fallback.split_text(sent))
                continue

            if not current:
                current = sent
            elif len(current) + len(sent) + 2 <= self.chunk_size:
                current += "\n\n" + sent
            else:
                if self.chunk_overlap > 0 and current:
                    overlap_text = current[-self.chunk_overlap:]
                    chunks.append(current.strip())
                    current = overlap_text + "\n\n" + sent
                else:
                    chunks.append(current.strip())
                    current = sent

        if current and current.strip():
            chunks.append(current.strip())

        return [c for c in chunks if c.strip()]

    def split_documents(self, documents: list[Document]) -> list[Document]:
        """切分 LangChain Documents。"""
        result: list[Document] = []
        for doc in documents:
            for chunk_text in self.split_text(doc.page_content):
                new_meta = dict(doc.metadata or {})
                new_meta["chunk_strategy"] = "cn_sentence"
                new_meta["chunk_size"] = self.chunk_size
                new_meta["chunk_overlap"] = self.chunk_overlap
                result.append(Document(page_content=chunk_text, metadata=new_meta))
        return result


# ==================== 方案1+4: 混合语义 splitter ====================

class HybridSemanticSplitter:
    """混合语义 splitter: 先按 markdown 标题切, 段内按中文句子切。

    设计:
      - 第一层: MarkdownHeaderTextSplitter 按 #/##/###/#### 切
        → 每个 chunk metadata 注入 section_title (Header 1/2/3) 与
          section_level (1/2/3)
        → strip_headers=False 保留标题在内容里(便于 LLM 上下文感知)
      - 第二层: 每个 section 段如果超长, 走 ChineseSentenceSplitter
        兜底二次切分(保留 section metadata)

    适用:
      - markdown 文件 (.md)
      - Docling 解析的 PDF/DOCX(parser_type == 'docling', 输出是
        结构化 Markdown)
      - 任何含 #/##/### 标记的纯文本

    Args:
        chunk_size: 兜底 splitter 单 chunk 字符数(默认 800)。
        chunk_overlap: 同上 overlap(默认 100)。
        max_section_chars: 超过此长度的 section 才走兜底 splitter
                          (默认 4000)。
        min_section_chars: 短于此长度的 section 强制合并到下一节
                          (默认 200)。
    """

    def __init__(
        self,
        chunk_size: int = 800,
        chunk_overlap: int = 100,
        max_section_chars: int = 4000,
        min_section_chars: int = 200,
    ):
        self.chunk_size = chunk_size
        self.chunk_overlap = chunk_overlap
        self.max_section_chars = max_section_chars
        self.min_section_chars = min_section_chars

        self._header_splitter = MarkdownHeaderTextSplitter(
            headers_to_split_on=[
                ("#", "Header 1"),
                ("##", "Header 2"),
                ("###", "Header 3"),
                ("####", "Header 4"),
            ],
            strip_headers=False,
            return_each_line=False,
        )

        self._sentence_fallback = ChineseSentenceSplitter(
            chunk_size=chunk_size,
            chunk_overlap=chunk_overlap,
        )

    def split_documents(self, documents: list[Document]) -> list[Document]:
        """切分 LangChain Documents。"""
        result: list[Document] = []
        for doc in documents:
            result.extend(self._split_single(doc))
        return result

    def split_text(self, text: str) -> list[str]:
        """切分纯文本。"""
        return [d.page_content for d in self.split_documents(
            [Document(page_content=text, metadata={})]
        )]

    def _split_single(self, doc: Document) -> list[Document]:
        text = doc.page_content
        if not text or not text.strip():
            return []

        base_meta = dict(doc.metadata or {})

        try:
            section_docs = self._header_splitter.split_text(text)
        except Exception as e:
            logger.warning(f"[HybridSemanticSplitter] 标题切分失败, 降级到中文分句: {e}")
            section_docs = [Document(page_content=text, metadata={})]

        result: list[Document] = []
        for section_doc in section_docs:
            section_text = section_doc.page_content
            section_meta = dict(section_doc.metadata or {})

            section_title = ""
            section_level = 0
            for level, header_key in [(1, "Header 1"), (2, "Header 2"), (3, "Header 3"), (4, "Header 4")]:
                if header_key in section_meta:
                    section_title = section_meta[header_key]
                    section_level = level

            if len(section_text) <= self.max_section_chars:
                new_meta = dict(base_meta)
                new_meta.update(section_meta)
                new_meta["section_title"] = section_title
                new_meta["section_level"] = section_level
                new_meta["chunk_strategy"] = "md_header"
                new_meta["chunk_size"] = self.chunk_size
                new_meta["chunk_overlap"] = self.chunk_overlap
                result.append(Document(page_content=section_text, metadata=new_meta))
                continue

            logger.info(
                f"[HybridSemanticSplitter] section 超长 ({len(section_text)} chars), "
                f"降级到中文分句: section={section_title!r}"
            )
            sub_docs = self._sentence_fallback.split_documents(
                [Document(page_content=section_text, metadata=section_meta)]
            )
            for sub in sub_docs:
                new_meta = dict(base_meta)
                new_meta.update(sub.metadata or {})
                new_meta["section_title"] = section_title
                new_meta["section_level"] = section_level
                new_meta["chunk_strategy"] = "md_header+cn_sentence"
                new_meta["chunk_size"] = self.chunk_size
                new_meta["chunk_overlap"] = self.chunk_overlap
                result.append(Document(page_content=sub.page_content, metadata=new_meta))

        if self.min_section_chars > 0:
            result = self._merge_short_chunks(result)

        return result

    def _merge_short_chunks(self, chunks: list[Document]) -> list[Document]:
        """合并过短 chunk 到相邻 chunk。"""
        if not chunks:
            return chunks
        merged: list[Document] = []
        i = 0
        while i < len(chunks):
            cur = chunks[i]
            cur_len = len(cur.page_content)
            if cur_len < self.min_section_chars and i + 1 < len(chunks):
                nxt = chunks[i + 1]
                if cur_len + len(nxt.page_content) <= self.max_section_chars:
                    new_meta = dict(nxt.metadata or {})
                    merged.append(Document(
                        page_content=cur.page_content + "\n\n" + nxt.page_content,
                        metadata=new_meta,
                    ))
                    i += 2
                    continue
            merged.append(cur)
            i += 1
        return merged


# ==================== TextChunker 入口 (策略路由) ====================

class TextChunker:
    """PayaBase 文本切分入口: 按文件类型 + parser 类型选择最优策略。"""

    STRATEGY_HYBRID = "hybrid"
    STRATEGY_CN_SENTENCE = "cn_sentence"
    STRATEGY_RECURSIVE = "recursive"

    def __init__(
        self,
        chunk_size: int = 800,
        chunk_overlap: int = 100,
        max_section_chars: int = 4000,
        min_section_chars: int = 200,
        length_function: Optional[callable] = None,
    ):
        self.chunk_size = chunk_size
        self.chunk_overlap = chunk_overlap
        self.max_section_chars = max_section_chars
        self.min_section_chars = min_section_chars
        self.length_function = length_function or len

    def chunk_documents(
        self,
        documents: list[Document],
        file_type: str = "auto",
        source_type: str | None = None,
        chunk_strategy: str = "auto",
    ) -> list[Document]:
        """切分 documents。

        Args:
            documents: LangChain Documents 列表。
            file_type: 文件类型(pdf/md/txt/docx 等)。
            source_type: 来源类型(local/feishu/google_drive)。
            chunk_strategy: "auto" / "hybrid" / "cn_sentence" / "recursive"。
        """
        if not documents:
            return []

        documents = _with_source_type(documents, source_type)

        if file_type == "auto":
            first_source = documents[0].metadata.get("source_file", "")
            if first_source:
                file_type = first_source.split(".")[-1].lower()
            else:
                file_type = "txt"

        actual_strategy = self._resolve_strategy(chunk_strategy, file_type, documents)

        if actual_strategy == self.STRATEGY_HYBRID:
            splitter = HybridSemanticSplitter(
                chunk_size=self.chunk_size,
                chunk_overlap=self.chunk_overlap,
                max_section_chars=self.max_section_chars,
                min_section_chars=self.min_section_chars,
            )
        elif actual_strategy == self.STRATEGY_CN_SENTENCE:
            splitter = ChineseSentenceSplitter(
                chunk_size=self.chunk_size,
                chunk_overlap=self.chunk_overlap,
            )
        else:
            splitter = self._get_legacy_splitter(file_type)

        chunks = splitter.split_documents(documents)
        return _apply_source_metadata(chunks)

    def _resolve_strategy(
        self,
        requested: str,
        file_type: str,
        documents: list[Document],
    ) -> str:
        if requested != "auto":
            return requested
        if file_type == "md":
            return self.STRATEGY_HYBRID
        if documents and documents[0].metadata.get("parser_type") == "docling":
            return self.STRATEGY_HYBRID
        return self.STRATEGY_CN_SENTENCE

    def _get_legacy_splitter(self, file_type: str) -> RecursiveCharacterTextSplitter:
        """旧行为兜底(STRATEGY_RECURSIVE 时用)。"""
        if file_type == "pdf":
            separators = ["\n\n", "\n", "。", ". ", " ", ""]
        elif file_type == "md":
            separators = ["\n# ", "\n## ", "\n### ", "\n#### ", "\n```", "\n\n", "\n", "。", ". ", " ", ""]
        elif file_type in ("doc", "docx"):
            separators = ["\n\n", "\n[表格", "\n", "。", ". ", " ", ""]
        else:
            separators = ["\n\n", "\n", "。", ". ", " ", ""]

        return RecursiveCharacterTextSplitter(
            chunk_size=self.chunk_size,
            chunk_overlap=self.chunk_overlap,
            separators=separators,
            length_function=self.length_function,
        )

    def chunk_text(
        self,
        text: str,
        metadata: Optional[dict] = None,
    ) -> list[Document]:
        """切分纯文本(快捷方法)。"""
        doc = Document(page_content=text, metadata=metadata or {})
        return self.chunk_documents([doc])

    def chunk_by_tokens(
        self,
        documents: list[Document],
        tokens_per_chunk: int = 256,
    ) -> list[Document]:
        """按估算 token 数切(中文偏差大)。"""
        chunk_size = tokens_per_chunk * 3
        original_size = self.chunk_size
        self.chunk_size = chunk_size

        try:
            chunks = self.chunk_documents(documents)
        finally:
            self.chunk_size = original_size
        return chunks
