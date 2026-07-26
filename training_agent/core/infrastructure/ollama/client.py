"""Ollama 模型列表适配器(infrastructure 层)。

实现 domain 层 ModelProviderPort 端口，通过 HTTP 调用 Ollama 的 /api/tags 接口
获取本地已拉取的模型列表。

与 infrastructure/minio/client.py、infrastructure/redis/client.py 平级。
"""
from __future__ import annotations

import logging

import requests

logger = logging.getLogger(__name__)


class OllamaModelProvider:
    """Ollama 模型提供者 —— 调用 GET {base_url}/api/tags 获取本地模型。"""

    def __init__(self, base_url: str, timeout: float = 5.0) -> None:
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout

    def list_available_models(self) -> list[dict]:
        """获取 Ollama 本地已有模型列表。

        超时或异常时返回空列表并记日志，不阻断主流程。
        """
        url = f"{self.base_url}/api/tags"
        try:
            resp = requests.get(url, timeout=self.timeout)
            resp.raise_for_status()
            data = resp.json()
            models = data.get("models", [])
            logger.info(
                "[Ollama] 获取模型列表成功, count=%d, models=%s",
                len(models),
                [m.get("name") for m in models],
            )
            return models
        except requests.ConnectionError:
            logger.warning("[Ollama] 连接失败(服务未启动?): %s", url)
            return []
        except requests.Timeout:
            logger.warning("[Ollama] 请求超时(%ss): %s", self.timeout, url)
            return []
        except Exception as exc:  # noqa: BLE001
            logger.warning("[Ollama] 获取模型列表异常: %s", exc)
            return []
