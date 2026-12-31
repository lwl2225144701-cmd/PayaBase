import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { AlertCircle, CheckCircle2, Info, X } from "lucide-react";

type ToastKind = "success" | "error" | "info";

export interface ToastOptions {
  key?: string;
  durationMs?: number;
}

interface ToastItem {
  id: number;
  key?: string;
  kind: ToastKind;
  message: string;
}

interface ToastContextValue {
  toast: (message: string, kind?: ToastKind, opts?: ToastOptions) => void;
}

const MAX_TOASTS = 2;
const ToastContext = createContext<ToastContextValue>({ toast: () => {} });

let nextToastId = 1;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const itemsRef = useRef<ToastItem[]>([]);
  const timersRef = useRef<Map<number, number>>(new Map());

  const clearTimer = useCallback((id: number) => {
    const timer = timersRef.current.get(id);
    if (timer !== undefined) {
      window.clearTimeout(timer);
      timersRef.current.delete(id);
    }
  }, []);

  const dismiss = useCallback(
    (id: number) => {
      clearTimer(id);
      const next = itemsRef.current.filter((item) => item.id !== id);
      itemsRef.current = next;
      setItems(next);
    },
    [clearTimer]
  );

  useEffect(() => {
    return () => {
      for (const timer of timersRef.current.values()) {
        window.clearTimeout(timer);
      }
      timersRef.current.clear();
    };
  }, []);

  const toast = useCallback(
    (message: string, kind: ToastKind = "info", opts?: ToastOptions) => {
      const durationMs = opts?.durationMs ?? (kind === "error" ? 4200 : 2400);
      const key = opts?.key;

      const current = itemsRef.current;
      const existing = key ? current.find((item) => item.key === key) : undefined;

      let targetId: number;
      let next: ToastItem[];

      if (existing) {
        targetId = existing.id;
        clearTimer(targetId);
        next = current.map((item) =>
          item.id === targetId ? { ...item, kind, message } : item
        );
      } else {
        targetId = nextToastId++;
        next = [...current, { id: targetId, key, kind, message }];
        if (next.length > MAX_TOASTS) {
          const evicted = next.slice(0, next.length - MAX_TOASTS);
          for (const old of evicted) {
            clearTimer(old.id);
          }
          next = next.slice(-MAX_TOASTS);
        }
      }

      itemsRef.current = next;
      setItems(next);

      const timer = window.setTimeout(() => dismiss(targetId), durationMs);
      timersRef.current.set(targetId, timer);
    },
    [clearTimer, dismiss]
  );

  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      <div
        className="pointer-events-none fixed bottom-5 left-1/2 z-[70] flex -translate-x-1/2 flex-col items-center gap-2"
        aria-live="polite"
      >
        {items.map((item) => (
          <div
            key={item.id}
            role={item.kind === "error" ? "alert" : "status"}
            title={item.message}
            className={[
              "animate-pop-in pointer-events-auto flex w-fit max-w-[min(92vw,420px)] items-center gap-2 rounded-full border px-3.5 py-2 text-[12.5px] font-medium shadow-float backdrop-blur-md transition-all",
              item.kind === "error"
                ? "border-conflict-border/80 bg-surface/95 text-ink dark:border-conflict-border/60 dark:bg-[#23181A]/95 dark:text-[#F4F4F5]"
                : "border-line/90 bg-surface/92 text-ink dark:border-white/[0.1] dark:bg-[#1C1C20]/92 dark:text-[#F4F4F5]",
            ].join(" ")}
          >
            {item.kind === "success" ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-aligned" />
            ) : item.kind === "error" ? (
              <AlertCircle className="h-3.5 w-3.5 shrink-0 text-conflict" />
            ) : (
              <Info className="h-3.5 w-3.5 shrink-0 text-accent" />
            )}
            <span className="min-w-0 truncate leading-none">{item.message}</span>
            <button
              type="button"
              onClick={() => dismiss(item.id)}
              className="-mr-1 shrink-0 rounded-full p-0.5 text-ink-muted/70 transition hover:bg-ink/[0.06] hover:text-ink dark:hover:bg-white/[0.08]"
              aria-label="关闭通知"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  return useContext(ToastContext);
}
