FROM python:3.11-slim AS python-service-base

WORKDIR /app

ENV PYTHONUNBUFFERED=1
ENV PYTHONDONTWRITEBYTECODE=1
ENV PIP_DEFAULT_TIMEOUT=1200
ENV PIP_RETRIES=12
ENV PIP_PROGRESS_BAR=off

# 构建容器内 apt 走国内镜像源直连；禁用 Docker 注入的坏转发代理(3128 对 deb 包返回 502)
RUN (sed -i 's|http://deb.debian.org/debian-security|https://mirrors.aliyun.com/debian-security|g; s|http://deb.debian.org/debian|https://mirrors.aliyun.com/debian|g' /etc/apt/sources.list.d/debian.sources 2>/dev/null || true) && \
    (sed -i 's|http://deb.debian.org/debian-security|https://mirrors.aliyun.com/debian-security|g; s|http://deb.debian.org/debian|https://mirrors.aliyun.com/debian|g' /etc/apt/sources.list 2>/dev/null || true) && \
    echo 'Acquire::http::Proxy "false";' > /etc/apt/apt.conf.d/99noprox && \
    echo 'Acquire::https::Proxy "false";' >> /etc/apt/apt.conf.d/99noprox

RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    apt-get update && apt-get install -y --no-install-recommends curl && rm -rf /var/lib/apt/lists/*

RUN pip config set global.index-url https://mirrors.cloud.tencent.com/pypi/simple/ && \
    pip config set global.trusted-host mirrors.cloud.tencent.com && \
    pip config set global.timeout 300

RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir \
    fastapi \
    uvicorn \
    httpx \
    pydantic \
    redis


FROM python-service-base AS ml-service-base

RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir numpy
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir torch==2.6.0
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir sentence-transformers modelscope transformers


FROM ml-service-base AS vector-runtime

COPY vector-service/main.py /app/main.py

EXPOSE 8001

CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8001"]


FROM ml-service-base AS rerank-runtime

COPY rerank-service/main.py /app/main.py

EXPOSE 8003

CMD ["python", "main.py"]


FROM python-service-base AS search-runtime

COPY search-service/main.py /app/main.py

EXPOSE 8004

CMD ["python", "main.py"]


# ---- Docling 内置文档解析服务（替代 quay.io/docling-serve 官方镜像）----
# 继承 ml-service-base。注意：pip 解析依赖时默认取最新版，docling 的 torch 约束
# 是 >=2.2.2,<3.0.0，若不锁定会解析到最新 torch + CUDA13 全家桶（~900MB）导致
# 缓存失效/重建时重复下载。显式锁住当前最新版本（torch 2.13.0 + docling 2.123.1），
# 与已构建镜像一致，重建时 pip 判定已满足直接复用，不再重新下载。
# 模型权重首次启动从 HuggingFace 下载，缓存到 HF_HOME（compose volume 持久化）。
FROM ml-service-base AS docling-runtime

RUN --mount=type=cache,target=/root/.cache/pip \
    apt-get update && apt-get install -y --no-install-recommends \
    libgl1 libglib2.0-0 libgomp1 && rm -rf /var/lib/apt/lists/*

ENV HF_HOME=/opt/app-root/src/.cache/huggingface

RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-cache-dir torch==2.13.0 docling==2.123.1 python-multipart

COPY docling-service/main.py /app/main.py

EXPOSE 5001

CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "5001"]
