// LLM 模型占位数据 + 类型
// 真实后端接入待 Phase 1 后端实现后,getAvailableModels / getCustomModels / setPreferredModel
// 全部改为调 /api/llm/*。

export type BuiltInModelId =
  | "builtin:deepseek-v4-flash"
  | "builtin:glm-5.2"
  | "builtin:hy3";

export type CustomModelId = `custom:${string}`;
export type ModelId = BuiltInModelId | CustomModelId;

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
  /** 内置模型是否已配置 api_key (.env 里有对应 key) */
  isConfigured: boolean;
}

export const BUILTIN_MODELS: LlmModelInfo[] = [
  {
    id: "builtin:deepseek-v4-flash",
    displayName: "DeepSeek-V4-Flash",
    shortName: "DS 快速",
    provider: "openai_compatible",
    baseUrl: "https://api.deepseek.com/v1",
    modelName: "deepseek-v4-flash",
    isBuiltIn: true,
    isConfigured: true,
  },
  {
    id: "builtin:glm-5.2",
    displayName: "GLM-5.2",
    shortName: "GLM 5.2",
    provider: "openai_compatible",
    baseUrl: "https://open.bigmodel.cn/api/paas/v4",
    modelName: "glm-5.2",
    isBuiltIn: true,
    isConfigured: true,
  },
  {
    id: "builtin:hy3",
    displayName: "Hy3",
    shortName: "Hy3",
    provider: "openai_compatible",
    baseUrl: "https://api.hy3.example/v1",
    modelName: "hy3",
    isNew: true,
    isBuiltIn: true,
    isConfigured: false,
  },
];

export const DEFAULT_MODEL_ID: ModelId = "builtin:deepseek-v4-flash";

export function getModelDisplayName(
  id: ModelId | null | undefined,
  customModels: LlmModelInfo[],
  /** true: 用 shortName(输入区 chip);false: 用 displayName(完整名) */
  short: boolean = false,
): string {
  if (!id) return "选择模型";
  const builtin = BUILTIN_MODELS.find((m) => m.id === id);
  if (builtin) return short && builtin.shortName ? builtin.shortName : builtin.displayName;
  const custom = customModels.find((m) => m.id === id);
  if (custom) return short && custom.shortName ? custom.shortName : custom.displayName;
  return "未知模型";
}