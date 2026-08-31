"""Docling 文档解析客户端（docling-serve HTTP API）。

调用 docling-serve (https://github.com/DS4SD/docling-serve) 的 REST API，
将 PDF/DOCX/PPTX/XLSX/图片等文档解析为 Markdown。

设计要点：
- 纯 HTTP 调用 sidecar 容器（与 vectord/rerankd/searchd 模式一致），不引入 docling 重依赖；
- 兼容新旧两代 API 路径：优先稳定版 /v1，404/405/501 时回退 /v1alpha；
- 任何失败（未配置/不可达/非 2xx/空结果）统一抛 domain 层 DocumentParseError，由调用方降级到内置解析器。
"""

from __future__ import annotations

import json
import logging

import httpx

from core.config import settings
from core.domain.document_parsing.port import DocumentParseError

logger = logging.getLogger(__name__)

# 解析选项：仅输出 Markdown；表格用 accurate 模式保结构；图片以占位符代替（不导出图片文件）
_PARSE_OPTIONS = {
    "to_formats": ["md"],
    "image_export_mode": "placeholder",
    "ocr": True,
    "table_mode": "accurate",
}

# 新旧两代 API 路径（按顺序尝试）
_CONVERT_PATHS = ("/v1/convert/file", "/v1alpha/convert/file")
_HEALTH_PATHS = ("/v1/health", "/v1alpha/health")


class DoclingClient:
    """docling-serve 同步 HTTP 客户端（解析发生在 Celery worker / 同步路径）。"""

    def __init__(self, base_url: str = "", timeout: float | None = None) -> None:
        self.base_url = (base_url or settings.docling_service_url or "").rstrip("/")
        self.timeout = timeout if timeout is not None else settings.docling_timeout

    @property
    def enabled(self) -> bool:
        """是否配置了 Docling 服务地址。未配置时调用方应直接走内置解析器。"""
        return bool(self.base_url)

    def health(self) -> bool:
        """健康检查。服务不可达或未配置时返回 False。"""
        if not self.enabled:
            return False
        for path in _HEALTH_PATHS:
            try:
                # trust_env=False: 内部服务调用,避免被 HTTP_PROXY 拐走(铁律,同 rerank/embedding)
                resp = httpx.get(f"{self.base_url}{path}", timeout=5.0, trust_env=False)
                if resp.status_code == 200:
                    return True
                if resp.status_code in (404, 405, 501):
                    continue
                return False
            except httpx.HTTPError as e:
                logger.warning("[Docling] health check failed: %s", e)
                return False
        return False

    def parse(self, filename: str, content: bytes, image_export_mode: str = "placeholder") -> str:
        """解析文档为 Markdown 文本。

        Args:
            filename: 原始文件名（含扩展名，docling-serve 据此识别格式）
            content: 文件字节
            image_export_mode: 图片导出模式 —
                placeholder: <!-- image --> 注释（索引用，chunk 无图片噪声）
                embedded: ![image](data:image/png;base64,...) 内嵌 base64（预览用）

        Returns:
            Markdown 文本

        Raises:
            DocumentParseError: 未配置、服务不可达、非 2xx 或结果为空
        """
        if not self.enabled:
            raise DocumentParseError("DOCLING_SERVICE_URL 未配置")

        last_error: DocumentParseError | None = None
        for path in _CONVERT_PATHS:
            url = f"{self.base_url}{path}"
            try:
                # trust_env=False: 内部服务调用,避免被 HTTP_PROXY 拐走(铁律,同 rerank/embedding)
                resp = httpx.post(
                    url,
                    files={"files": (filename, content)},
                    data={"options": json.dumps(dict(_PARSE_OPTIONS, image_export_mode=image_export_mode))},
                    timeout=self.timeout,
                    trust_env=False,
                )
            except httpx.HTTPError as e:
                raise DocumentParseError(f"请求失败: {e}") from e

            # API 路径不存在时尝试回退到旧版路径
            if resp.status_code in (404, 405, 501):
                last_error = DocumentParseError(f"{path} 不可用: HTTP {resp.status_code}")
                continue

            if resp.status_code >= 400:
                raise DocumentParseError(f"HTTP {resp.status_code}: {resp.text[:200]}")

            try:
                payload = resp.json()
            except ValueError as e:
                raise DocumentParseError(f"响应非 JSON: {resp.text[:200]}") from e

            md_content = self._extract_md_content(payload)
            if md_content:
                logger.info(
                    "[Docling] 解析成功: file=%s, path=%s, md长度=%d",
                    filename, path, len(md_content),
                )
                return md_content
            raise DocumentParseError("响应缺少 md_content")

        raise last_error or DocumentParseError("无可用 API 路径")

    def parse_dual(self, filename: str, content: bytes) -> tuple[str, str | None]:
        """一次转换同时获取两种图片导出的 Markdown（索引链路专用）。

        服务端 both 模式只做一次转换(25-30s 大头), 双导出(瞬间):
        - placeholder 版 → 分块/向量化(chunk 纯文本)
        - embedded 版    → 落 MinIO 供文档预览直读(含 base64 图片)

        Returns:
            (placeholder_md, embedded_md) —
            服务端为旧版(不支持 both)时 embedded_md 为 None,
            调用方应仅使用 placeholder_md 并跳过预览全文落存。

        Raises:
            DocumentParseError: 未配置、服务不可达、非 2xx 或结果为空
        """
        if not self.enabled:
            raise DocumentParseError("DOCLING_SERVICE_URL 未配置")

        last_error: DocumentParseError | None = None
        for path in _CONVERT_PATHS:
            url = f"{self.base_url}{path}"
            try:
                resp = httpx.post(
                    url,
                    files={"files": (filename, content)},
                    data={"options": json.dumps(dict(_PARSE_OPTIONS, image_export_mode="both"))},
                    timeout=self.timeout,
                    trust_env=False,
                )
            except httpx.HTTPError as e:
                raise DocumentParseError(f"请求失败: {e}") from e

            if resp.status_code in (404, 405, 501):
                last_error = DocumentParseError(f"{path} 不可用: HTTP {resp.status_code}")
                continue
            if resp.status_code >= 400:
                raise DocumentParseError(f"HTTP {resp.status_code}: {resp.text[:200]}")

            try:
                payload = resp.json()
            except ValueError as e:
                raise DocumentParseError(f"响应非 JSON: {resp.text[:200]}") from e

            doc = self._extract_document(payload)
            placeholder_md = (doc.get("md_content_placeholder") or "").strip()
            embedded_md = (doc.get("md_content") or "").strip()
            if placeholder_md:
                logger.info(
                    "[Docling] 双导出成功: file=%s, path=%s, placeholder=%d字, embedded=%d字",
                    filename, path, len(placeholder_md), len(embedded_md),
                )
                return placeholder_md, (embedded_md or None)
            # 旧版服务不识别 both: md_content 是单模式导出, 无 placeholder 字段
            if embedded_md:
                logger.info(
                    "[Docling] 服务端不支持 both, 降级单模式: file=%s, %d字",
                    filename, len(embedded_md),
                )
                return embedded_md, None
            raise DocumentParseError("响应缺少 md_content")

        raise last_error or DocumentParseError("无可用 API 路径")

    @staticmethod
    def _extract_document(payload: dict) -> dict:
        """从响应中提取 document 对象(单文件/多文件两种形态)。"""
        if not isinstance(payload, dict):
            return {}
        doc = payload.get("document")
        if isinstance(doc, dict):
            return doc
        results = payload.get("results")
        if isinstance(results, list) and results:
            first = results[0]
            if isinstance(first, dict) and isinstance(first.get("document"), dict):
                return first["document"]
        return {}

    @staticmethod
    def _extract_md_content(payload: dict) -> str:
        """从响应中提取 Markdown。

        单文件响应: {"success": true, "document": {"md_content": ...}}
        多文件响应: {"success": true, "results": [{"filename": ..., "document": {...}}]}
        """
        return DoclingClient._extract_document(payload).get("md_content") or ""


_client: DoclingClient | None = None


def get_docling_client() -> DoclingClient:
    """获取 DoclingClient 单例（按 settings 配置）。"""
    global _client
    if _client is None:
        _client = DoclingClient()
    return _client
