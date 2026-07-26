"""查询时 agentic RAG 所需 prompt：相关性自评 + 查询改写/分解。

用于让模型在检索后判断「够不够」，不够则改写查询或拆子问题再次检索，
实现「搜不到继续搜」的迭代自检索（agentic RAG）。
"""

RETRIEVAL_EVAL_SYSTEM_PROMPT = (
    "你是一个检索质量评审员。给定用户问题和已从知识库检索到的片段，"
    "判断这些片段是否足以准确、完整地回答用户问题。"
    "只依据提供的片段判断，不要依赖你自己的知识。"
)

RETRIEVAL_EVAL_USER_PROMPT = (
    "用户问题：\n{query}\n\n"
    "已检索到的知识库片段（最多 {max_chunks} 条）：\n{chunks}\n\n"
    "请严格只输出一个 JSON 对象，不要有任何额外文字：\n"
    "{{\n"
    '  "sufficient": true 或 false,  // 片段是否足以准确回答用户问题\n'
    '  "missing_aspects": ["仍缺失的关键点或需要澄清的方面"],  // sufficient=false 时必填\n'
    '  "suggested_rewrite": "若需更优检索，给出改写后的查询；不需要则为空字符串"\n'
    "}}"
)

QUERY_REWRITE_SYSTEM_PROMPT = (
    "你是查询改写专家。基于用户原始问题和检索评审反馈，"
    "生成更利于知识库检索的查询。可以换表述、补专业术语、把复杂问题拆成子问题。"
)

QUERY_REWRITE_USER_PROMPT = (
    "用户原始问题：\n{query}\n\n"
    "检索评审反馈（缺失点 / 建议）：\n{feedback}\n\n"
    "请严格只输出一个 JSON 对象，不要有任何额外文字：\n"
    '{{"queries": ["改写查询1", "改写查询2"]}}'
)
