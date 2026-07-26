"""Fernet 对称加密: 用于加密用户自定义模型的 api_key。

设计:
- 密钥从 .env 的 LLM_ENCRYPTION_KEY 读取(32-byte url-safe base64)。
- 加解密仅在服务端进行, 密文存 user_custom_models.api_key_encrypted(BYTEA)。
- 明文 api_key 不落库、不返回前端。
- 换密钥会导致旧密文无法解密(设计如此, 提示管理员)。

依赖 cryptography 库(已随 python-jose[cryptography] 安装)。
为避免密钥缺失时拖垮整个应用启动, 在首次使用时才真正加载 Fernet。
"""
from __future__ import annotations

import logging

from core.config import settings

logger = logging.getLogger(__name__)

_KEY_CACHE = None  # 延迟加载, 避免缺失密钥时模块导入即崩


class EncryptionKeyMissing(Exception):
    """LLM_ENCRYPTION_KEY 未配置或格式非法。"""


def is_encryption_configured() -> bool:
    return bool((settings.llm_encryption_key or "").strip())


def _get_fernet():
    global _KEY_CACHE
    if _KEY_CACHE is not None:
        return _KEY_CACHE

    # 延迟导入: 即便 cryptography 未安装, 只要不调用加解密就不会崩。
    from cryptography.fernet import Fernet, InvalidToken  # noqa: F401 (InvalidToken 供 decrypt 用)

    key = (settings.llm_encryption_key or "").strip()
    if not key:
        raise EncryptionKeyMissing(
            "LLM_ENCRYPTION_KEY 未配置,无法加解密自定义模型 api_key。"
            "请在 .env 设置(可运行 scripts/init_llm_encryption_key.py 生成)后重启服务。"
        )
    try:
        fernet = Fernet(key.encode("utf-8"))
    except Exception as exc:  # noqa: BLE001
        raise EncryptionKeyMissing(
            f"LLM_ENCRYPTION_KEY 格式非法(需 32-byte url-safe base64): {exc}"
        ) from exc

    _KEY_CACHE = fernet
    return fernet


def encrypt_api_key(plain: str | None) -> bytes | None:
    """加密明文 api_key -> 密文字节;空/None 返回 None(Ollama 等免密钥场景)。"""
    if plain is None or plain == "":
        return None
    return _get_fernet().encrypt(plain.encode("utf-8"))


def decrypt_api_key(token: bytes | None):
    """解密密文 -> 明文;None 返回 None。密钥不匹配抛 cryptography.fernet.InvalidToken。"""
    if token is None:
        return None
    return _get_fernet().decrypt(token).decode("utf-8")
