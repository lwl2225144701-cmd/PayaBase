import { useCallback, useEffect, useState } from "react";
import { ExternalLink, Loader2, RefreshCw, X } from "lucide-react";
import { api } from "@/lib/api";
import { connectorStatusDotClass } from "@/lib/feishu";
import { useI18n } from "@/lib/i18n";
import type { FeishuLoginSession, FeishuStatus } from "@/types";
import { FeishuLogo } from "./FeishuLogo";
import { useToast } from "./Toast";

interface ConnectorsModalProps {
  open: boolean;
  feishuStatus: FeishuStatus | null;
  onClose: () => void;
  onStatusUpdated: (status: FeishuStatus) => void;
}

const DEFAULT_INSTALL_CMD = "npx @larksuite/cli@latest install";

export function ConnectorsModal({
  open,
  feishuStatus,
  onClose,
  onStatusUpdated,
}: ConnectorsModalProps) {
  const { locale } = useI18n();
  const { toast } = useToast();
  const [activeConnector, setActiveConnector] = useState<"feishu" | "notion">("feishu");
  const [status, setStatus] = useState<FeishuStatus | null>(feishuStatus);
  const [loading, setLoading] = useState(false);
  const [startingLogin, setStartingLogin] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [loginSession, setLoginSession] = useState<FeishuLoginSession | null>(null);

  useEffect(() => {
    setStatus(feishuStatus);
  }, [feishuStatus]);

  const refreshStatus = useCallback(
    async (silent = false, sessionId = "") => {
      if (!silent) setLoading(true);
      try {
        const latest = await api.getFeishuStatus(sessionId);
        setStatus(latest);
        onStatusUpdated(latest);
        if (latest.login_session) {
          setLoginSession(latest.login_session);
        }
        if (latest.state === "connected" && sessionId) {
          setLoginSession(null);
          toast(
            locale === "zh"
              ? `已连接飞书${latest.account_name ? `（${latest.account_name}）` : ""}`
              : `Connected to Feishu${latest.account_name ? ` (${latest.account_name})` : ""}`,
            "success"
          );
        } else if (!silent && !sessionId && latest.state === "connected") {
          toast(
            locale === "zh"
              ? `连接正常${latest.account_name ? `（${latest.account_name}）` : ""}`
              : "Connected",
            "success"
          );
        }
        return latest;
      } catch (err) {
        if (!silent) {
          toast(
            err instanceof Error
              ? err.message
              : locale === "zh"
                ? "检测连接器状态失败"
                : "Failed to check connector status",
            "error"
          );
        }
        return null;
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [locale, onStatusUpdated, toast]
  );

  // Refresh live state whenever modal opens
  useEffect(() => {
    if (!open) return;
    void refreshStatus(true);
  }, [open, refreshStatus]);

  // Poll login session while pending
  useEffect(() => {
    if (!open || !loginSession || loginSession.status !== "pending") return;
    const timer = window.setInterval(() => {
      void refreshStatus(true, loginSession.session_id).then((latest) => {
        if (!latest) return;
        const sess = latest.login_session;
        if (latest.state === "connected" || sess?.status === "completed") {
          setLoginSession(null);
        } else if (sess?.status === "failed" || sess?.status === "expired") {
          toast(
            sess.message ||
              (locale === "zh" ? "授权登录未完成，请重试" : "Authorization did not complete"),
            "error"
          );
        }
      });
    }, 2000);
    return () => window.clearInterval(timer);
  }, [open, loginSession, refreshStatus, locale, toast]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  const handleStartLogin = async () => {
    setStartingLogin(true);
    try {
      const sess = await api.startFeishuLogin();
      setLoginSession(sess);
      if (sess.auth_url) {
        window.open(sess.auth_url, "_blank", "noopener,noreferrer");
      }
    } catch (err) {
      toast(
        err instanceof Error
          ? err.message
          : locale === "zh"
            ? "发起飞书授权失败"
            : "Failed to start Feishu login",
        "error"
      );
    } finally {
      setStartingLogin(false);
    }
  };

  const handleLogout = async () => {
    setLoggingOut(true);
    try {
      await api.logoutFeishu();
      setLoginSession(null);
      const next: FeishuStatus = {
        ...(status ?? { installed: true }),
        state: "logged_out",
        installed: true,
        logged_in: false,
        account_name: "",
        open_id: "",
        missing_scopes: [],
        login_session: undefined,
      };
      setStatus(next);
      onStatusUpdated(next);
      toast(locale === "zh" ? "已退出登录" : "Logged out", "info");
    } catch (err) {
      toast(
        err instanceof Error
          ? err.message
          : locale === "zh"
            ? "退出登录失败"
            : "Logout failed",
        "error"
      );
    } finally {
      setLoggingOut(false);
    }
  };

  const copyText = (text: string, msg: string) => {
    if (navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(text);
    }
    toast(msg, "success");
  };

  if (!open) return null;

  const feishuState = status?.state ?? "not_installed";
  const dotClass = connectorStatusDotClass(feishuState);
  const installCmd = status?.install_command || DEFAULT_INSTALL_CMD;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/35 p-4 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="animate-pop-in flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-line bg-surface shadow-2xl dark:bg-[#1C1C20]"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-label={locale === "zh" ? "连接器" : "Connectors"}
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b border-line px-5 py-3.5">
          <h2 className="text-[15px] font-semibold text-ink">
            {locale === "zh" ? "连接器" : "Connectors"}
          </h2>
          <div className="flex items-center gap-1">
            <button
              type="button"
              disabled={loading}
              onClick={() => void refreshStatus(false)}
              title={locale === "zh" ? "刷新状态" : "Refresh status"}
              className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink disabled:opacity-45"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
            </button>
            <button
              type="button"
              onClick={onClose}
              aria-label={locale === "zh" ? "关闭" : "Close"}
              className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Body: Left Connector Nav + Right Single-Card Detail */}
        <div className="flex min-h-[300px] flex-1 flex-col overflow-hidden sm:flex-row">
          <aside className="w-full shrink-0 border-b border-line bg-subtle/35 p-2.5 sm:w-44 sm:border-b-0 sm:border-r dark:bg-[#141416]">
            <div className="space-y-1">
              <button
                type="button"
                onClick={() => setActiveConnector("feishu")}
                className={[
                  "flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-xs transition",
                  activeConnector === "feishu"
                    ? "bg-accent-soft font-semibold text-accent"
                    : "font-medium text-ink-secondary hover:bg-subtle hover:text-ink",
                ].join(" ")}
              >
                <span className="flex items-center gap-2">
                  <FeishuLogo className="h-4 w-4 shrink-0" />
                  <span>{locale === "zh" ? "飞书" : "Feishu"}</span>
                </span>
                <span className={`h-1.5 w-1.5 rounded-full ${dotClass}`} />
              </button>

              <button
                type="button"
                onClick={() => setActiveConnector("notion")}
                className={[
                  "flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-xs transition",
                  activeConnector === "notion"
                    ? "bg-accent-soft font-semibold text-accent"
                    : "font-medium text-ink-secondary hover:bg-subtle hover:text-ink",
                ].join(" ")}
              >
                <span className="flex items-center gap-2">
                  <span className="flex h-4 w-4 items-center justify-center rounded border border-line bg-surface font-serif text-[10px] font-bold text-ink dark:bg-[#252529]">
                    N
                  </span>
                  <span>Notion</span>
                </span>
                <span className="text-[10.5px] text-ink-muted">
                  {locale === "zh" ? "规划中" : "Planned"}
                </span>
              </button>
            </div>
          </aside>

          <section className="scrollbar-thin flex-1 overflow-y-auto p-5">
            {activeConnector === "notion" ? (
              <div className="flex h-full items-center justify-center py-12 text-xs text-ink-muted">
                {locale === "zh" ? "Notion · 规划中" : "Notion · Planned"}
              </div>
            ) : (
              <>
                {/* Top Row: Feishu Icon + Status Pill */}
                <div className="flex items-center gap-3">
                  <span className="flex h-10 w-10 items-center justify-center rounded-xl border border-line bg-surface shadow-sm dark:bg-[#252529]">
                    <FeishuLogo className="h-6 w-6" />
                  </span>
                  <div className="flex items-center gap-2">
                    <h3 className="text-[15px] font-semibold text-ink">
                      {locale === "zh" ? "飞书" : "Feishu"}
                    </h3>
                    {feishuState === "connected" ? (
                      <span className="inline-flex items-center gap-1 rounded-full bg-aligned-soft px-2 py-0.5 text-[11px] font-medium text-aligned">
                        <span className="h-1.5 w-1.5 rounded-full bg-aligned" />
                        {locale === "zh" ? "已连接" : "Connected"}
                      </span>
                    ) : feishuState === "logged_out" ? (
                      <span className="inline-flex items-center gap-1 rounded-full bg-warn-soft px-2 py-0.5 text-[11px] font-medium text-warn">
                        <span className="h-1.5 w-1.5 rounded-full bg-warn" />
                        {locale === "zh" ? "未登录" : "Signed Out"}
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1 rounded-full bg-subtle px-2 py-0.5 text-[11px] font-medium text-ink-muted">
                        {locale === "zh" ? "未安装 CLI" : "CLI Not Found"}
                      </span>
                    )}
                  </div>
                </div>

                {/* Single Compact Status Card */}
                <div className="mt-5">
                  {feishuState === "connected" ? (
                    <div className="rounded-xl border border-line bg-subtle/35 p-4 dark:bg-[#141416]">
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="min-w-0">
                          <div className="truncate text-xs font-semibold text-ink">
                            {locale === "zh" ? "账号：" : "Account: "}
                            {status?.account_name || status?.open_id || (locale === "zh" ? "已登录" : "Signed in")}
                          </div>
                          <div className="mt-1 truncate font-mono text-[11px] text-ink-muted">
                            {status?.app_id ? `${status.app_id} · ` : ""}
                            {locale === "zh" ? "本机 lark-cli" : "Local lark-cli"}
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-1.5">
                          <button
                            type="button"
                            disabled={loading}
                            onClick={() => void refreshStatus(false)}
                            className="rounded-lg border border-line bg-surface px-2.5 py-1.5 text-xs text-ink-secondary transition hover:text-ink disabled:opacity-45 dark:bg-[#252529]"
                          >
                            {locale === "zh" ? "重新检测" : "Re-check"}
                          </button>
                          <button
                            type="button"
                            disabled={loggingOut}
                            onClick={() => void handleLogout()}
                            className="rounded-lg border border-line bg-surface px-2.5 py-1.5 text-xs text-ink-secondary transition hover:border-conflict-border hover:bg-conflict-soft hover:text-conflict disabled:opacity-45 dark:bg-[#252529]"
                          >
                            {loggingOut
                              ? locale === "zh"
                                ? "退出中..."
                                : "Signing out..."
                              : locale === "zh"
                                ? "退出"
                                : "Sign out"}
                          </button>
                        </div>
                      </div>

                      {status?.missing_scopes && status.missing_scopes.length > 0 && (
                        <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-warn-border/80 bg-warn-soft/50 px-3 py-2 text-[11.5px] text-warn">
                          <span className="truncate">
                            {locale === "zh"
                              ? `缺少只读权限：${status.missing_scopes.join("、")}`
                              : `Missing readonly scopes: ${status.missing_scopes.join(", ")}`}
                          </span>
                          <button
                            type="button"
                            disabled={startingLogin}
                            onClick={() => void handleStartLogin()}
                            className="shrink-0 font-medium underline"
                          >
                            {locale === "zh" ? "补充授权" : "Authorize"}
                          </button>
                        </div>
                      )}
                    </div>
                  ) : feishuState === "logged_out" ? (
                    <div className="rounded-xl border border-warn-border/80 bg-warn-soft/35 p-4 dark:bg-[#231E15]">
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="text-xs font-medium text-ink">
                          {locale === "zh" ? "未登录飞书账号" : "Not signed in to Feishu"}
                        </div>
                        <button
                          type="button"
                          disabled={startingLogin}
                          onClick={() => void handleStartLogin()}
                          className="sapphire-enamel inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-semibold disabled:opacity-50"
                        >
                          {startingLogin ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <ExternalLink className="h-3.5 w-3.5" />
                          )}
                          <span>{locale === "zh" ? "授权登录" : "Sign in"}</span>
                        </button>
                      </div>

                      {loginSession && (
                        <div className="animate-pop-in mt-3 rounded-xl border border-accent-border bg-surface p-3 dark:bg-[#1C1C20]">
                          <div className="flex items-center justify-between text-xs text-accent">
                            <span className="inline-flex items-center gap-1.5">
                              {loginSession.status === "pending" && (
                                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                              )}
                              <span>
                                {loginSession.status === "pending"
                                  ? locale === "zh"
                                    ? "等待授权"
                                    : "Waiting for authorization"
                                  : loginSession.message ||
                                    (locale === "zh" ? "授权已结束" : "Session ended")}
                              </span>
                            </span>
                            {loginSession.user_code && (
                              <span className="font-mono text-[11px] text-ink-muted">
                                {loginSession.user_code}
                              </span>
                            )}
                          </div>

                          <div className="mt-2 flex items-center justify-between gap-2 rounded-lg border border-line bg-subtle/50 px-2.5 py-1.5 font-mono text-[11px] text-ink dark:bg-[#141416]">
                            <a
                              href={loginSession.auth_url}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="truncate text-accent hover:underline"
                            >
                              {loginSession.auth_url}
                            </a>
                            <button
                              type="button"
                              onClick={() =>
                                copyText(
                                  loginSession.auth_url,
                                  locale === "zh" ? "已复制授权链接" : "Copied auth link"
                                )
                              }
                              className="shrink-0 font-sans text-accent hover:underline"
                            >
                              {locale === "zh" ? "复制" : "Copy"}
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="rounded-xl border border-line bg-subtle/35 p-4 dark:bg-[#141416]">
                      <div className="text-xs font-medium text-ink">
                        {locale === "zh" ? "未检测到本机 lark-cli" : "Local lark-cli not found"}
                      </div>
                      <div className="mt-2.5 flex items-center justify-between gap-2 rounded-xl border border-line bg-surface px-3 py-2 font-mono text-xs text-ink dark:bg-[#1C1C20]">
                        <span className="truncate">{installCmd}</span>
                        <button
                          type="button"
                          onClick={() =>
                            copyText(
                              installCmd,
                              locale === "zh" ? "已复制安装命令" : "Copied install command"
                            )
                          }
                          className="shrink-0 rounded-lg border border-line px-2 py-0.5 font-sans text-[11px] text-ink-secondary transition hover:text-ink"
                        >
                          {locale === "zh" ? "复制" : "Copy"}
                        </button>
                      </div>
                      <div className="mt-3 flex justify-end">
                        <button
                          type="button"
                          disabled={loading}
                          onClick={() => void refreshStatus(false)}
                          className="sapphire-enamel rounded-xl px-3.5 py-1.5 text-xs font-semibold disabled:opacity-50"
                        >
                          {loading
                            ? locale === "zh"
                              ? "检测中..."
                              : "Checking..."
                            : locale === "zh"
                              ? "重新检测"
                              : "Re-check"}
                        </button>
                      </div>
                    </div>
                  )}

                  {status?.error && (
                    <div className="mt-3 rounded-xl border border-conflict-border bg-conflict-soft px-3 py-2 text-xs text-conflict">
                      {status.error}
                    </div>
                  )}
                </div>
              </>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
