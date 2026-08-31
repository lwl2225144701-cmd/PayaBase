"""Docling Service — 自托管文档解析服务（内置到本项目，不依赖外部镜像）。

用 docling 库将 PDF/DOCX 解析为 Markdown，暴露与官方 docling-serve 兼容的
REST 端点：``/v1/convert/file`` 与 ``/v1/health``（同时兼容 ``/v1alpha`` 旧路径）。
后端 ``core/infrastructure/docling/client.py`` 已按该响应格式对接，因此用自建设
服务替换官方镜像对调用方完全透明——celery-worker 的 ``DOCLING_SERVICE_URL`` 不变。

构建：由 ``infra/service-images.Dockerfile`` 的 ``docling-runtime`` 阶段打包。
模型权重首次启动从 HuggingFace 下载，缓存至 ``HF_HOME``（由 compose 的 volume 持久化）。

依赖：docling（pip 安装，CPU onnx 推理，无需 torch）。

options 消费说明（2026-08）：调用方传入的 ``options`` JSON 中，本服务消费
``image_export_mode``：
  - ``placeholder``（默认）：``<!-- image -->`` 注释占位 —— 索引链路用，chunk 纯文本；
  - ``embedded``：``![image](data:image/...;base64,...)`` 内嵌 —— 文档预览用，前端直接渲染。
其余字段（ocr / table_mode）暂不消费，保持既有转换行为不变。
"""
from __future__ import annotations

import io
import json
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

# 按图片导出模式缓存的 converter（模型权重只加载一次；不同模式独立实例）
_converters: dict = {}


def _build_converter(image_export_mode: str):
    """按 image_export_mode 构建 DocumentConverter。

    embedded 模式必须在**转换期**生成图片（generate_picture_images），
    否则 export_to_markdown(image_mode=EMBEDDED) 时无图可嵌。
    其余模式（placeholder/referenced）用默认 converter，
    行为与旧版完全一致（不生成图片，输出 <!-- image --> 占位符）。
    """
    from docling.document_converter import DocumentConverter

    if image_export_mode != "embedded":
        return DocumentConverter()

    format_options = {}
    try:
        from docling.datamodel.base_models import InputFormat
        from docling.datamodel.pipeline_options import PdfPipelineOptions
        from docling.document_converter import PdfFormatOption

        pdf_opts = PdfPipelineOptions()
        pdf_opts.generate_picture_images = True
        format_options[InputFormat.PDF] = PdfFormatOption(pipeline_options=pdf_opts)

        # DOCX 同样开启图片生成；老版本 docling 无该选项时降级（DOCX 回到占位符）
        try:
            from docling.datamodel.pipeline_options import WordPipelineOptions
            from docling.document_converter import WordFormatOption

            word_opts = WordPipelineOptions()
            word_opts.generate_picture_images = True
            format_options[InputFormat.DOCX] = WordFormatOption(
                pipeline_options=word_opts
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("DOCX 图片生成选项不可用, DOCX 预览将退回占位符: %s", e)
    except Exception as e:  # noqa: BLE001
        logger.warning("构建 embedded 选项失败, 回退默认 converter: %s", e)
        return DocumentConverter()

    return DocumentConverter(format_options=format_options)


def get_converter(image_export_mode: str = "placeholder"):
    """懒加载并按模式缓存 DocumentConverter（模型权重在此首次触发下载）。"""
    key = (image_export_mode or "placeholder").lower()
    if key not in _converters:
        logger.info("Initializing DocumentConverter (image_export_mode=%s)...", key)
        _converters[key] = _build_converter(key)
        logger.info("DocumentConverter ready (image_export_mode=%s)", key)
    return _converters[key]


def _export_markdown(result, image_export_mode: str) -> str:
    """按 image_export_mode 导出 Markdown。

    老版本 docling 的 export_to_markdown 无 image_mode 参数（或枚举缺失）时，
    回退默认导出（等价 placeholder），保证服务不 500。
    """
    try:
        # 新版 docling（2.123+）：ImageRefMode 在 docling_core.types.doc
        try:
            from docling_core.types.doc import ImageRefMode as _ImageRefMode

            mode_map = {
                "placeholder": _ImageRefMode.PLACEHOLDER,
                "embedded": _ImageRefMode.EMBEDDED,
                "referenced": _ImageRefMode.REFERENCED,
            }
            default_mode = _ImageRefMode.PLACEHOLDER
        except ImportError:
            # 旧版 docling：ImageExportMode 在 docling.datamodel.base_models
            from docling.datamodel.base_models import ImageExportMode as _ImageRefMode

            mode_map = {
                "placeholder": _ImageRefMode.PLACEHOLDER,
                "embedded": _ImageRefMode.EMBEDDED,
                "referenced": _ImageRefMode.REFERENCED,
            }
            default_mode = _ImageRefMode.PLACEHOLDER
        mode = mode_map.get(image_export_mode, default_mode)
        return result.document.export_to_markdown(image_mode=mode)
    except TypeError:
        # export_to_markdown 不支持 image_mode 形参（老版本）
        logger.warning("export_to_markdown 不支持 image_mode, 按默认导出")
        return result.document.export_to_markdown()
    except ImportError:
        logger.warning("ImageExportMode/ImageRefMode 均不可用, 按默认导出")
        return result.document.export_to_markdown()


def _extract_error(result) -> str:
    """从 docling 转换结果中提取具体错误信息。

    docling 2.123+ 的 ConversionResult 无 error_message 属性，真实错误在
    ``errors``（List[Tuple[name, Exception]]）中；旧版/其他形态兜底取
    ``error`` 字段，避免把失败原因吞成 "unknown"。
    """
    raw = getattr(result, "errors", None)
    if raw:
        items = raw if isinstance(raw, (list, tuple)) else [raw]
        parts = []
        for item in items:
            if isinstance(item, (tuple, list)) and len(item) >= 2:
                parts.append(f"{item[0]}: {item[1]}")
            else:
                parts.append(str(item))
        if parts:
            return "; ".join(parts)
    return getattr(result, "error", None) or "unknown"


def _convert_bytes(filename: str, content: bytes, options: dict | None = None) -> dict:
    """用 docling 把单个文件的字节解析为 Markdown。

    返回要合并进 document 对象的字段:
    - 单模式: {"md_content": <该模式导出的 md>}
    - both 模式: {"md_content": <embedded 版>, "md_content_placeholder": <placeholder 版>}
      一次转换(25-30s 大头)双导出(瞬间), 供索引同时获得
      纯文本 chunk 源与带内嵌图片的预览全文, 省去第二次解析。
    """
    options = options or {}
    image_mode = (options.get("image_export_mode") or "placeholder").lower()

    # both 与 embedded 同样需要转换期生成图片, 复用 embedded converter
    converter = get_converter(
        "embedded" if image_mode in ("embedded", "both") else "placeholder"
    )
    try:
        from docling.datamodel.base_models import DocumentStream

        source = DocumentStream(name=filename, stream=io.BytesIO(content))
    except Exception:
        # 老版本 docling 无 DocumentStream，退而直接传字节流
        source = io.BytesIO(content)
    result = converter.convert(source)
    status = getattr(result, "status", "success")
    if status != "success":
        raise RuntimeError(f"docling 转换失败: {_extract_error(result)}")

    if image_mode == "both":
        return {
            "md_content": _export_markdown(result, "embedded"),
            "md_content_placeholder": _export_markdown(result, "placeholder"),
        }
    return {"md_content": _export_markdown(result, image_mode)}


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
    - 多文件: ``{"success": true, "results": [{"filename": ..., "document": {...}}]}``

    ``options``（JSON 字符串）由调用方传入，本服务消费 ``image_export_mode``：
    - ``placeholder``（默认）/ ``embedded``：单模式，document 只含 ``md_content``；
    - ``both``：一次转换双导出，document 含 ``md_content``（embedded 版）与
      ``md_content_placeholder``（占位符版），供索引链路同时取两种产物。
    其余字段暂不消费。
    """
    if not files:
        raise HTTPException(status_code=400, detail="未提供文件")

    try:
        opts = json.loads(options) if options else {}
        if not isinstance(opts, dict):
            opts = {}
    except Exception:
        opts = {}
        logger.warning("options 非法 JSON, 已忽略: %r", (options or "")[:200])

    outputs = []
    try:
        for f in files:
            content = await f.read()
            doc_fields = _convert_bytes(f.filename or "document", content, options=opts)
            outputs.append({"filename": f.filename, "document": doc_fields})
    except Exception as e:  # 转换失败 -> 调用方据此降级到内置解析器
        logger.exception("[Docling] 解析失败: %s", e)
        raise HTTPException(status_code=500, detail=f"解析失败: {e}")

    if len(outputs) == 1:
        return {"success": True, "document": outputs[0]["document"]}
    return {"success": True, "results": outputs}


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=5001)
