import { createContext, useContext, useEffect, useState, type ReactNode } from "react";

export type ThemeId = "parchment" | "forest" | "daylight" | "obsidian";

export interface ThemeOption {
  id: ThemeId;
  name: string;
  subtitle: string;
  swatchBg: string;
  swatchAccent: string;
  isDark?: boolean;
}

export const THEMES: ThemeOption[] = [
  {
    id: "parchment",
    name: "羊皮纸",
    subtitle: "暖白书页 · 陶土",
    swatchBg: "#F5F1EA",
    swatchAccent: "#BE5630",
  },
  {
    id: "forest",
    name: "松烟墨",
    subtitle: "雾青宣纸 · 墨绿",
    swatchBg: "#EEF3F0",
    swatchAccent: "#1F6E58",
  },
  {
    id: "daylight",
    name: "极昼蓝",
    subtitle: "清爽冷白 · 钴蓝",
    swatchBg: "#F1F5FB",
    swatchAccent: "#2554C7",
  },
  {
    id: "obsidian",
    name: "曜石夜",
    subtitle: "深邃暗夜 · 暖金",
    swatchBg: "#16191F",
    swatchAccent: "#E08A54",
    isDark: true,
  },
];

const STORAGE_KEY = "payabase_theme";

interface ThemeContextValue {
  theme: ThemeId;
  setTheme: (id: ThemeId) => void;
}

const ThemeContext = createContext<ThemeContextValue>({
  theme: "parchment",
  setTheme: () => {},
});

function readInitialTheme(): ThemeId {
  const saved = localStorage.getItem(STORAGE_KEY);
  if (saved && THEMES.some((t) => t.id === saved)) {
    return saved as ThemeId;
  }
  return "parchment";
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<ThemeId>(readInitialTheme);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    localStorage.setItem(STORAGE_KEY, theme);
  }, [theme]);

  return (
    <ThemeContext.Provider value={{ theme, setTheme: setThemeState }}>
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme() {
  return useContext(ThemeContext);
}
