// LLM 模型类型定义 + 工具函数
// 模型列表统一从后端 GET /api/llm/models 获取，前端不再硬编码。

export type ModelId = string;

export type Provider = "openai" | "openai_compatible" | "ollama";

export interface LlmModelInfo {
  id: ModelId;
  displayName: string;
  /** 输入区 chip 用的简称,空则用 displayName */
  shortName?: string;
  provider: Provider;
  baseUrl?: string;
  modelName?: string;
  isNew?: boolean;
  isBuiltIn: boolean;
  /** 是否已配置可用 (api_key 已配 / Ollama 免密钥) */
  isConfigured: boolean;
}

/** 从动态模型列表中查找展示名。不再依赖硬编码列表。 */
export function getModelDisplayName(
  id: ModelId | null | undefined,
  models: LlmModelInfo[],
  /** true: 用 shortName(输入区 chip);false: 用 displayName(完整名) */
  short: boolean = false,
): string {
  if (!id) return "选择模型";
  const found = models.find((m) => m.id === id);
  if (found) return short && found.shortName ? found.shortName : found.displayName;
  return "未知模型";
}
