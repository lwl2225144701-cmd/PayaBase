import io
import logging
import os
import tempfile
import uuid

from fastapi import APIRouter, Query, UploadFile
from starlette.concurrency import run_in_threadpool

from api.deps import CurrentUser, DBSession
from api.schemas.common import Response
from api.schemas.doc import (
    ChunkPageResponse,
    ChunkResponse,
    DocumentContentResponse,
    DocumentFromSourceRequest,
    DocumentListResponse,
    DocumentPageResponse,
    DocumentResponse,
)
from core.application.documents import ImportDocumentUseCase
from core.config import settings
from core.domain.knowledge_base.aggregates import Document as DomainDocument
from core.exceptions import NotFoundException
from core.infrastructure.db.repositories import (
    ChunkRepositoryImpl,
    DocumentRepositoryImpl,
)
from core.infrastructure.minio.client import get_minio_client
from core.infrastructure.redis.client import get_redis_client
from core.permissions import require_visible_kb
from models.tables import Document

logger = logging.getLogger(__name__)

router = APIRouter()

# 文档原文预览缓存（docling 单次解析约 25-30s，不缓存则每次打开详情都重跑）。
# 使用独立 db，与 intent(db2) / rerank(db3) 隔离。
_doc_content_cache = get_redis_client(db=4)


def _doc_content_cache_key(doc_id: str, file_hash: str | None) -> str:
    """缓存 key 带上 file_hash：文档内容变化时 key 自动失效，无需显式清理。

    v2: 预览切换为 embedded 图片导出后升版, 立即失效旧版(placeholder)缓存,
    避免重建 docling 容器后仍命中无图旧缓存。
    """
    return f"doc:content:v2:{doc_id}:{file_hash or 'none'}"


def _load_stored_preview_markdown(doc_id: str) -> str | None:
    """读取索引时落存的完整 Markdown（MinIO parsed/{doc_id}.md）。

    方案 B 预览主路径: 索引任务双导出的 embedded 版全文直接读,
    零解析。对象不存在(存量文档未回填)或读取失败返回 None, 调用方走旧路径。
    """
    try:
        resp = get_minio_client().get_object(settings.minio_bucket, f"parsed/{doc_id}.md")
        try:
            data = resp.read()
        finally:
            resp.close()
            resp.release_conn()
        text = data.decode("utf-8")
        return text if text.strip() else None
    except Exception as e:
        # 存量文档无该对象属常态(NoSuchKey), 静默走旧路径; 其他异常记警告
        logger.info(f"[DocumentContent] MinIO 全文未命中({type(e).__name__}), 走旧路径: doc_id={doc_id}")
        return None


def _try_docling_extract(file_data: bytes, file_ext: str, doc_id: str) -> str | None:
    """优先用 Docling 端口提取预览文本。未配置或失败时返回 None（降级内置提取）。"""
    from core.application.document_parsing import get_document_parser
    from core.domain.document_parsing.port import DocumentParseError

    parser = get_document_parser()
    if parser is None:
        return None
    # 文件名带上文档 id 前缀：解析服务日志里能区分是哪份文档（原先统一为 preview.* 无法定位）
    # 预览走 embedded：图片内嵌 base64 直接渲染给前端；索引侧不传参默认 placeholder，chunk 保持纯文本。
    try:
        parsed = parser.parse(f"{doc_id[:8]}-preview.{file_ext}", file_data, image_export_mode="embedded")
    except DocumentParseError as e:
        logger.warning(f"[DocPreview] Docling 提取失败，降级到内置提取: {e}")
        return None
    if not parsed.content or not parsed.content.strip():
        return None
    return parsed.content


def _extract_text(file_data: bytes, file_ext: str, doc_id: str) -> str:
    """从原始文件字节提取可预览文本（用于文档切片详情页）。"""
    file_ext = file_ext.lower().lstrip(".")
    if file_ext in ("pdf", "docx"):
        # 优先 Docling（预览即结构化 Markdown，表格/多栏还原更好），失败降级内置提取
        docling_md = _try_docling_extract(file_data, file_ext, doc_id)
        if docling_md is not None:
            return docling_md

    if file_ext == "pdf":
        from pypdf import PdfReader

        reader = PdfReader(io.BytesIO(file_data))
        return "\n".join(page.extract_text() or "" for page in reader.pages)
    elif file_ext in ("md", "txt"):
        return file_data.decode("utf-8", errors="replace")
    elif file_ext in ("docx",):
        from docx import Document as DocxDocument

        with tempfile.NamedTemporaryFile(suffix=".docx", delete=False) as tmp:
            tmp.write(file_data)
            tmp_path = tmp.name
        try:
            doc = DocxDocument(tmp_path)
            return "\n".join(p.text for p in doc.paragraphs)
        finally:
            os.unlink(tmp_path)
    else:
        return file_data.decode("utf-8", errors="replace")


def _document_response(
    doc: Document,
    status_override: str | None = None,
    chunk_count: int | None = None,
) -> DocumentResponse:
    return DocumentResponse(
        id=str(doc.id),
        knowledge_base_id=str(doc.knowledge_base_id),
        title=doc.title,
        file_path=doc.file_path,
        file_type=doc.file_type,
        file_size=doc.file_size,
        status=status_override or doc.status,
        source_type=doc.source_type or "local",
        source_url=doc.source_url,
        indexed_at=doc.indexed_at,
        created_at=doc.created_at,
        chunk_count=chunk_count if chunk_count is not None else (doc.chunk_count or 0),
    )


@router.get("")
async def list_documents(
    kb_id: str,
    db: DBSession,
    current_user: CurrentUser,
    page: int = 1,
    page_size: int = 20,
    with_total: bool = Query(False, description="返回分页元数据 (total / page / page_size / counts)"),
    q: str | None = Query(None, description="按 title 模糊搜索"),
    status: str | None = Query(None, description="文档状态过滤: ready / indexing / pending / error"),
    sort: str = Query("created_desc", description="排序: created_desc / created_asc / name_asc / name_desc"),
):
    """
    文档列表接口。

    兼容原则:
    - with_total=False: 返回 { code, data: [...items] }, 旧调用方不受影响。
    - with_total=True: 返回 DocumentPageResponse (items + total + page + page_size + counts)。
    """
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))

    # 过滤 + 排序 + 分页 + 计数 全部下沉至 DocumentRepository
    items, total, counts = await DocumentRepositoryImpl(db).list_by_kb_paginated(
        kb_id=kb.id,
        page=page,
        page_size=page_size,
        q=q,
        status=status,
        sort=sort,
    )

    items_dto = [
        DocumentListResponse(
            id=str(doc.id),
            title=doc.title,
            file_type=doc.file_type,
            file_size=doc.file_size,
            status=doc.status,
            source_type=doc.source_type or "local",
            chunk_count=doc.chunk_count or 0,
            created_at=doc.created_at,
        )
        for doc in items
    ]

    # 兼容模式: 直接返回 items
    if not with_total:
        return Response(data=items_dto)

    # 完整分页模式: 返回 total + counts
    return Response(data=DocumentPageResponse(
        items=items_dto,
        total=total,
        page=page,
        page_size=page_size,
        counts=counts,
    ))


@router.post("", response_model=Response[DocumentResponse])
async def upload_document(
    kb_id: str,
    file: UploadFile,
    db: DBSession,
    current_user: CurrentUser,
):
    """上传文档API - 支持幂等性、文件校验、Celery任务队列"""
    logger.info(f"[Upload] 进入上传函数, kb_id={kb_id}, filename={file.filename}")

    file_ext = file.filename.split(".")[-1].lower() if file.filename else ""
    file_content = await file.read()

    use_case = ImportDocumentUseCase(db)
    result = await use_case.upload_document(
        kb_id=kb_id,
        filename=file.filename or "untitled",
        content=file_content,
        file_type=file_ext,
        current_user=current_user,
    )

    return Response(
        data=_document_response(result.document, result.status_override),
        msg=result.message,
    )


@router.post("/from-source", response_model=Response[DocumentResponse])
async def import_from_source(
    kb_id: str,
    body: DocumentFromSourceRequest,
    db: DBSession,
    current_user: CurrentUser,
):
    """从外部源导入文档（飞书、Google Drive等）"""
    use_case = ImportDocumentUseCase(db)
    result = await use_case.import_from_source(
        kb_id=kb_id,
        source_type=body.source_type,
        url=body.url,
        title=body.title,
        current_user=current_user,
    )

    return Response(
        data=_document_response(result.document, result.status_override),
        msg=result.message,
    )


@router.get("/{doc_id}", response_model=Response[DocumentResponse])
async def get_document(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
):
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))
    doc = await DocumentRepositoryImpl(db).get_by_id(uuid.UUID(doc_id))
    if not doc or doc.knowledge_base_id != kb.id:
        raise NotFoundException("Document not found")

    # 切片数量走实时 count，避免与 /chunks 接口的 total 不一致
    chunk_count = await ChunkRepositoryImpl(db).count_by_document(doc.id)
    return Response(data=_document_response(doc, chunk_count=chunk_count))


def _load_and_cache_document_text(
    doc_id: str,
    file_path: str,
    file_type: str,
    file_hash: str | None,
) -> str:
    """读取原文并解析为可预览文本，同时回填缓存。

    **同步阻塞函数**：MinIO 读取 + docling 解析单次约 25-30s，若直接在 async 路由里
    调用会阻塞整个事件循环，导致解析期间所有请求全部卡死。必须由调用方丢进线程池。
    """
    try:
        minio_client = get_minio_client()
        response = minio_client.get_object(settings.minio_bucket, file_path)
        file_data = response.read()
    except Exception as e:
        logger.warning(f"[DocumentContent] 读取 MinIO 失败: {file_path}, error={e}")
        raise NotFoundException("Document content not available") from e

    text = _extract_text(file_data, file_type, doc_id)

    if text:
        try:
            # set(ex=) 而非 setex：redis-py 2.6.12+ 已废弃 setex
            _doc_content_cache.set(
                _doc_content_cache_key(doc_id, file_hash),
                text,
                ex=settings.doc_content_cache_ttl_sec,
            )
        except Exception as e:
            logger.warning(f"[DocumentContent] 写入缓存失败: {e}")

    return text


@router.get("/{doc_id}/content", response_model=Response[DocumentContentResponse])
async def get_document_content(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
):
    """文档原文（提取文本）预览接口。"""
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))
    doc = await DocumentRepositoryImpl(db).get_by_id(uuid.UUID(doc_id))
    if not doc or doc.knowledge_base_id != kb.id:
        raise NotFoundException("Document not found")

    # 路径 1(方案 B, 零解析): 索引时已把完整 Markdown 落存 MinIO parsed/{doc_id}.md,
    # 直接读取, 毫秒级返回。对象不存在(存量文档)或读取失败时走旧路径。
    stored_md = await run_in_threadpool(_load_stored_preview_markdown, str(doc.id))
    if stored_md:
        logger.info(f"[DocumentContent] 命中 MinIO 全文 doc_id={doc.id}")
        return Response(data=DocumentContentResponse(content=stored_md))

    # 路径 2(存量兜底): 解析结果缓存命中直接返回，避免重复跑 docling（单次 25-30s）
    cache_key = _doc_content_cache_key(str(doc.id), doc.file_hash)
    try:
        cached = _doc_content_cache.get(cache_key)
    except Exception as e:
        cached = None
        logger.warning(f"[DocumentContent] 读取缓存失败（降级为直接解析）: {e}")

    if cached:
        logger.info(f"[DocumentContent] 命中缓存 doc_id={doc.id}")
        return Response(data=DocumentContentResponse(content=cached))

    # 路径 2(续): 读原文 + 解析是同步阻塞（约 25-30s），丢到线程池执行，避免阻塞事件循环
    text = await run_in_threadpool(
        _load_and_cache_document_text,
        str(doc.id),
        doc.file_path,
        doc.file_type,
        doc.file_hash,
    )

    return Response(data=DocumentContentResponse(content=text))


@router.get("/{doc_id}/chunks", response_model=Response[ChunkPageResponse])
async def list_document_chunks(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
    page: int = Query(1, ge=1),
    page_size: int = Query(10, ge=1, le=100),
    q: str | None = Query(None, description="按内容 / section_title / chunk_id 搜索"),
    status: str | None = Query(None, description="切片状态: indexed / pending / error"),
):
    """文档切片分页列表接口。"""
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))
    doc = await DocumentRepositoryImpl(db).get_by_id(uuid.UUID(doc_id))
    if not doc or doc.knowledge_base_id != kb.id:
        raise NotFoundException("Document not found")

    chunks, total = await ChunkRepositoryImpl(db).list_by_document_paginated(
        doc.id,
        page=page,
        page_size=page_size,
        q=q,
        status=status,
    )

    embedding_model = kb.embedding_model
    items: list[ChunkResponse] = []
    for chunk in chunks:
        meta = chunk.meta or {}
        items.append(
            ChunkResponse(
                id=str(chunk.id),
                document_id=str(chunk.document_id),
                chunk_id=meta.get("chunk_id") or str(chunk.id),
                content=chunk.content,
                section_title=meta.get("section_title"),
                page_number=meta.get("page_number"),
                start_offset=meta.get("start_offset"),
                end_offset=meta.get("end_offset"),
                token_count=chunk.token_count or 0,
                character_count=len(chunk.content),
                vector_status="indexed" if chunk.vector is not None else "pending",
                embedding_model=embedding_model,
                created_at=None,
                meta=meta,
            )
        )

    return Response(
        data=ChunkPageResponse(
            items=items,
            total=total,
            page=page,
            page_size=page_size,
        )
    )


@router.post("/{doc_id}/reindex", response_model=Response[None])
async def reindex_document(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
):
    use_case = ImportDocumentUseCase(db)
    await use_case.reindex_document(
        kb_id=kb_id, doc_id=doc_id, current_user=current_user
    )
    return Response(data=None, msg="索引任务已启动")


@router.get("/{doc_id}/indexing-status", response_model=Response[dict])
async def get_indexing_status(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
):
    kb = await require_visible_kb(db, current_user, uuid.UUID(kb_id))
    doc = await DocumentRepositoryImpl(db).get_by_id(uuid.UUID(doc_id))
    if not doc or doc.knowledge_base_id != kb.id:
        raise NotFoundException("Document not found")

    chunk_count = await ChunkRepositoryImpl(db).count_by_document(doc.id)

    # 进度优先用存储值，否则由领域实体推导（ready→100, indexing→min(chunk*10,90), else→0）
    progress = doc.progress or DomainDocument.from_orm(doc).derive_progress()

    return Response(data={
        "id": str(doc.id),
        "title": doc.title,
        "status": doc.status,
        "error_message": getattr(doc, 'error_message', None),
        "indexed_at": doc.indexed_at.isoformat() if doc.indexed_at else None,
        "chunk_count": chunk_count,
        "progress": progress,
    })


@router.delete("/{doc_id}", response_model=Response[None])
async def delete_document(
    kb_id: str,
    doc_id: str,
    db: DBSession,
    current_user: CurrentUser,
):
    use_case = ImportDocumentUseCase(db)
    await use_case.delete_document(
        kb_id=kb_id, doc_id=doc_id, current_user=current_user
    )
    return Response(data=None)
