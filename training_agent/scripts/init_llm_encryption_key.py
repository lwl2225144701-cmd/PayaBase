"""生成 LLM_ENCRYPTION_KEY 并写入 .env(若不存在)。

多模型可配置功能用 Fernet 对称加密保护用户自定义模型的 api_key。
本脚本生成 32-byte url-safe base64 密钥,追加到 .env 的 LLM_ENCRYPTION_KEY。

注意:
- 密钥一旦用于加密数据后**不要更换**,否则旧密文无法解密。
- 重复运行不会覆盖已存在的 LLM_ENCRYPTION_KEY。
"""
from __future__ import annotations

import os
import sys

from cryptography.fernet import Fernet

ENV_PATH = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), ".env")


def main() -> int:
    if not os.path.exists(ENV_PATH):
        print(f"[init] .env 不存在: {ENV_PATH},请先创建(可复制 .env.example)", file=sys.stderr)
        return 1

    with open(ENV_PATH, "r", encoding="utf-8") as f:
        content = f.read()

    if "LLM_ENCRYPTION_KEY=" in content:
        print("[init] .env 已含 LLM_ENCRYPTION_KEY,跳过(如需重置请手动删除该行后重跑)。")
        return 0

    key = Fernet.generate_key().decode("utf-8")
    with open(ENV_PATH, "a", encoding="utf-8") as f:
        f.write(f"\n# 多模型可配置: 用户自定义模型 api_key 的 Fernet 加密密钥\n")
        f.write(f"LLM_ENCRYPTION_KEY={key}\n")

    print("[init] 已生成并写入 LLM_ENCRYPTION_KEY 到 .env")
    print("       请勿在已加密数据后更换此密钥,否则旧密文无法解密。")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
