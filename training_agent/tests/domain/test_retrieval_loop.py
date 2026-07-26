"""agentic RAG 检索循环纯逻辑 + LLM 自评/改写单测。"""

import pytest

from core.domain.agent.retrieval_loop import (
    RetrievalEval,
    should_continue_retrieval,
)
from core.llm import retrieval_agent as ra


# ---------- 纯逻辑：解析 ----------

def test_eval_from_raw_valid():
    ev = RetrievalEval.from_raw('{"sufficient": false, "missing_aspects": ["X"], "suggested_rewrite": "q2"}')
    assert ev.sufficient is False
    assert ev.missing_aspects == ["X"]
    assert ev.suggested_rewrite == "q2"


def test_eval_from_raw_code_fence():
    ev = RetrievalEval.from_raw('```json\n{"sufficient": true}\n```')
    assert ev.sufficient is True


def test_eval_from_raw_invalid_falls_back_safe():
    # 解析失败 → 安全降级 sufficient=True，避免无限循环
    ev = RetrievalEval.from_raw("not json at all", default_sufficient=True)
    assert ev.sufficient is True
    ev2 = RetrievalEval.from_raw("", default_sufficient=False)
    assert ev2.sufficient is False


def test_eval_from_raw_non_dict_falls_back():
    ev = RetrievalEval.from_raw("[1,2,3]")
    assert ev.sufficient is True


def test_next_queries_prefers_rewrite():
    ev = RetrievalEval(sufficient=False, suggested_rewrite="改写后的查询")
    assert ev.next_queries("原问题") == ["改写后的查询"]


def test_next_queries_fallback_original():
    ev = RetrievalEval(sufficient=False, suggested_rewrite=None)
    assert ev.next_queries("原问题") == ["原问题"]


# ---------- 纯逻辑：循环决策 ----------

def test_should_continue_budget_exhausted():
    ev = RetrievalEval(sufficient=False)
    assert should_continue_retrieval(0, 3, ev, budget_remaining=0) is False


def test_should_continue_last_round():
    ev = RetrievalEval(sufficient=False)
    # round_idx=2 且 max_rounds=3 → 已是最后一轮
    assert should_continue_retrieval(2, 3, ev, budget_remaining=5) is False


def test_should_continue_sufficient():
    ev = RetrievalEval(sufficient=True)
    assert should_continue_retrieval(0, 3, ev, budget_remaining=5) is False


def test_should_continue_yes():
    ev = RetrievalEval(sufficient=False)
    assert should_continue_retrieval(0, 3, ev, budget_remaining=5) is True


# ---------- LLM 调用（mock）----------

class _FakeClient:
    def __init__(self, resp):
        self._resp = resp

    def chat(self, messages):
        return self._resp


@pytest.fixture
def fake_llm(monkeypatch):
    def _factory(purpose="chat", timeout=None):
        return _FakeClient(monkeypatch.getattr(ra, "_LAST_RESP", ""))

    # 用闭包保存响应
    captured = {}

    def _factory2(purpose="chat", timeout=None):
        return _FakeClient(captured["resp"])

    monkeypatch.setattr(ra, "get_llm_client", _factory2)
    return captured


@pytest.mark.asyncio
async def test_evaluate_retrieval_no_chunks_insufficient(monkeypatch):
    ev = await ra.evaluate_retrieval("q", [], timeout=1)
    assert ev.sufficient is False
    assert "未检索" in ev.missing_aspects[0]


@pytest.mark.asyncio
async def test_evaluate_retrieval_llm_insufficient(monkeypatch):
    captured = {}
    monkeypatch.setattr(ra, "get_llm_client", lambda purpose="chat", timeout=None: _FakeClient(captured["resp"]))
    captured["resp"] = '{"sufficient": false, "missing_aspects": ["细节缺失"], "suggested_rewrite": "更具体的查询"}'
    ev = await ra.evaluate_retrieval("q", [{"content": "片段"}], timeout=1)
    assert ev.sufficient is False
    assert ev.suggested_rewrite == "更具体的查询"


@pytest.mark.asyncio
async def test_evaluate_retrieval_llm_failure_safe(monkeypatch):
    def _boom(purpose="chat", timeout=None):
        raise RuntimeError("llm down")

    monkeypatch.setattr(ra, "get_llm_client", _boom)
    # 失败 → 降级 sufficient=True（停止检索）
    ev = await ra.evaluate_retrieval("q", [{"content": "片段"}], timeout=1)
    assert ev.sufficient is True


@pytest.mark.asyncio
async def test_rewrite_query_returns_list(monkeypatch):
    captured = {}
    monkeypatch.setattr(ra, "get_llm_client", lambda purpose="chat", timeout=None: _FakeClient(captured["resp"]))
    captured["resp"] = '{"queries": ["改写A", "改写B"]}'
    out = await ra.rewrite_query("原问题", RetrievalEval(sufficient=False, missing_aspects=["X"]), timeout=1)
    assert out == ["改写A", "改写B"]


@pytest.mark.asyncio
async def test_rewrite_query_failure_fallback(monkeypatch):
    def _boom(purpose="chat", timeout=None):
        raise RuntimeError("llm down")

    monkeypatch.setattr(ra, "get_llm_client", _boom)
    out = await ra.rewrite_query("原问题", RetrievalEval(sufficient=False), timeout=1)
    assert out == ["原问题"]
