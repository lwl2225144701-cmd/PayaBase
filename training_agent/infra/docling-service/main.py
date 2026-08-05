"""Docling Service — 自托管文档解析服务（内置到本项目，不依赖外部镜像）。

用 docling 库将 PDF/DOCX 解析为 Markdown，暴露与官方 docling-serve 兼容的
REST 端点：``/v1/convert/file`` 与 ``/v1/health``（同时兼容 ``/v1alpha`` 旧路径）。
后端 ``core/infrastructure/docling/client.py`` 已按该响应格式对接，因此用自建设
服务替换官方镜像对调用方完全透明——celery-worker 的 ``DOCLING_SERVICE_URL`` 不变。

构建：由 ``infra/service-images.Dockerfile`` 的 ``docling-runtime`` 阶段打包。
模型权重首次启动从 HuggingFace 下载，缓存至 ``HF_HOME``（由 compose 的 volume 持久化）。

依赖：docling（pip 安装，CPU onnx 推理，无需 torch）。
"""
from __future__ import annotations

import io
import logging
from typing import List

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.middleware.cors import CORSMiddleware

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger("docling-service")

app = FastAPI(title="Docling Service (built-in)")

app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

_converter = None


def get_converter():
    """懒加载 DocumentConverter（模型权重在此首次触发下载）。"""
    global _converter
    if _converter is None:
        from docling.document_converter import DocumentConverter

        logger.info("Initializing DocumentConverter...")
        _converter = DocumentConverter()
        logger.info("DocumentConverter ready")
    return _converter


def _convert_bytes(filename: str, content: bytes) -> str:
    """用 docling 把单个文件的字节解析为 Markdown 文本。"""
    converter = get_converter()
    try:
        from docling.datamodel.base_models import DocumentStream

        source = DocumentStream(name=filename, stream=io.BytesIO(content))
    except Exception:
        # 老版本 docling 无 DocumentStream，退而直接传字节流
        source = io.BytesIO(content)
    result = converter.convert(source)
    status = getattr(result, "status", "success")
    if status != "success":
        raise RuntimeError(
            f"docling 转换失败: {getattr(result, 'error_message', 'unknown')}"
        )
    return result.document.export_to_markdown()


@app.get("/v1/health")
@app.get("/v1alpha/health")
def health():
    return {"status": "ok"}


@app.post("/v1/convert/file")
@app.post("/v1alpha/convert/file")
async def convert_file(
    files: List[UploadFile] = File(...),
    options: str = Form("{}"),
):
    """解析上传的文件为 Markdown。

    响应格式对齐 docling-serve：
    - 单文件: ``{"success": true, "document": {"md_content": "..."}}``
    - 多文件: ``{"success": true, "results": [{"filename": ..., "document": {"md_content": "..."}}]}``

    ``options``（JSON 字符串）由调用方传入，本服务按 docling 默认转换即可，
    默认即结构化 Markdown 导出（标题/表格/列表保留），可满足检索切片需求。
    """
    if not files:
        raise HTTPException(status_code=400, detail="未提供文件")

    outputs = []
    try:
        for f in files:
            content = await f.read()
            md = _convert_bytes(f.filename or "document", content)
            outputs.append({"filename": f.filename, "document": {"md_content": md}})
    except Exception as e:  # 转换失败 -> 调用方据此降级到内置解析器
        logger.exception("[Docling] 解析失败: %s", e)
        raise HTTPException(status_code=500, detail=f"解析失败: {e}")

    if len(outputs) == 1:
        return {"success": True, "document": outputs[0]["document"]}
    return {"success": True, "results": outputs}


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=5001)
