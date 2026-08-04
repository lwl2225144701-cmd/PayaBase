"""索引管道 Docling 接入测试：成功走 Markdown 分块，失败降级内置解析器。"""

from unittest.mock import MagicMock, patch

from langchain_core.documents import Document as LCDocument

from core.domain.document_parsing.port import DocumentParseError, ParsedDocument
from core.tasks.indexing import build_chunks_data, parse_document_to_langchain

KB, DOC, TENANT = "kb-1", "doc-1", "tenant-1"


def _fake_parser(md: str | None = None, raise_error: bool = False):
    parser = MagicMock()
    parser.available = True
    if raise_error:
        parser.parse.side_effect = DocumentParseError("服务不可达")
    else:
        parser.parse.return_value = ParsedDocument(content=md, content_format="markdown", parser_name="docling")
    return parser


def test_pdf_docling_success_metadata_and_markdown_chunking():
    md = "# 第一章\n\n正文一\n\n## 第二节\n\n正文二"
    with patch("core.application.document_parsing.get_document_parser", return_value=_fake_parser(md)):
        docs = parse_document_to_langchain(
            file_data=b"%PDF-fake", file_ext="pdf",
            kb_id=KB, doc_id=DOC, tenant_id=TENANT, title="测试文档",
        )

    assert len(docs) == 1
    meta = docs[0].metadata
    assert meta["parser_type"] == "docling"
    assert meta["content_format"] == "markdown"
    assert meta["file_type"] == "pdf"
    assert meta["title"] == "测试文档"

    # docling 产出走 md 分块策略
    chunks = build_chunks_data(docs, "pdf")
    assert chunks and all(c["chunk_type"] == "md_structured" for c in chunks)


def test_pdf_docling_failure_falls_back_to_pdfparser():
    fallback_doc = LCDocument(page_content="pypdf 提取文本", metadata={"page": 1})
    with (
        patch("core.application.document_parsing.get_document_parser", return_value=_fake_parser(raise_error=True)),
        patch("core.rag.pdf_parser.PDFParser") as mock_cls,
    ):
        mock_cls.return_value.extract.return_value = [fallback_doc]
        docs = parse_document_to_langchain(
            file_data=b"%PDF-fake", file_ext="pdf",
            kb_id=KB, doc_id=DOC, tenant_id=TENANT,
        )

    assert len(docs) == 1
    assert docs[0].page_content == "pypdf 提取文本"
    assert docs[0].metadata["parser_type"] == "pdf"


def test_pdf_docling_not_configured_falls_back():
    fallback_doc = LCDocument(page_content="内置解析", metadata={})
    with (
        patch("core.application.document_parsing.get_document_parser", return_value=None),
        patch("core.rag.pdf_parser.PDFParser") as mock_cls,
    ):
        mock_cls.return_value.extract.return_value = [fallback_doc]
        docs = parse_document_to_langchain(
            file_data=b"%PDF-fake", file_ext="pdf",
            kb_id=KB, doc_id=DOC, tenant_id=TENANT,
        )

    assert docs[0].metadata["parser_type"] == "pdf"


def test_docx_docling_empty_result_falls_back():
    """Docling 返回空内容时应降级到 python-docx 解析。"""
    import io
    from docx import Document as DocxDocument

    buf = io.BytesIO()
    d = DocxDocument()
    d.add_paragraph("word 段落内容")
    d.save(buf)
    docx_bytes = buf.getvalue()

    with patch("core.application.document_parsing.get_document_parser", return_value=_fake_parser(md="   ")):
        docs = parse_document_to_langchain(
            file_data=docx_bytes, file_ext="docx",
            kb_id=KB, doc_id=DOC, tenant_id=TENANT,
        )

    assert len(docs) == 1
    assert docs[0].metadata["parser_type"] == "word"
    assert "word 段落内容" in docs[0].page_content
