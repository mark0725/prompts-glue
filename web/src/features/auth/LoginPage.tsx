import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { LogIn } from "lucide-react";
import { api } from "@/api";
import { useAuthStore } from "@/store/auth";
import { Button, Card, Input, Spinner } from "@/components/ui";
import { Logo } from "@/components/Logo";
import type { AuthMethodsResponse } from "@/types";

const OIDC_ERROR_MESSAGES: Record<string, string> = {
  oidc_not_enabled: "当前未启用单点登录，请使用其他方式登录",
  oidc_unavailable: "单点登录服务暂时不可用，请稍后重试",
  oidc_provider_error: "身份认证未完成或已取消，请重试",
  oidc_state_invalid: "登录状态已过期，请重新发起登录",
  user_disabled: "该账号已被禁用，请联系管理员",
  oidc_auth_failed: "单点登录失败，请稍后重试",
};

function safeRedirectPath(raw?: string | null): string {
  if (!raw || !raw.startsWith("/") || raw.startsWith("//")) return "/";
  return raw;
}

function buildOIDCLoginURL(baseURL: string, redirect?: string): string {
  const target = safeRedirectPath(redirect);
  if (target === "/") return baseURL;
  const sep = baseURL.includes("?") ? "&" : "?";
  return `${baseURL}${sep}redirect=${encodeURIComponent(target)}`;
}

export function LoginPage() {
  const navigate = useNavigate();
  const location = useLocation();
  const { user, initialized, login, exchangeOIDC, loading, error } = useAuthStore();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [authConfig, setAuthConfig] = useState<AuthMethodsResponse | null>(null);
  const [configLoading, setConfigLoading] = useState(true);
  const [oidcError, setOidcError] = useState("");
  const [loggedOut, setLoggedOut] = useState(false);
  const [redirecting, setRedirecting] = useState(false);
  const [exchanging, setExchanging] = useState(false);
  const handledQueryRef = useRef(false);
  const autoRedirectedRef = useRef(false);

  const from = safeRedirectPath((location.state as { from?: string } | null)?.from);

  // 已登录访问登录页直接回跳目标页。
  useEffect(() => {
    if (user) {
      navigate(from, { replace: true });
    }
  }, [user, from, navigate]);

  // 处理 OIDC 回调交换码、错误码与主动退出标记。
  useEffect(() => {
    if (handledQueryRef.current) return;
    handledQueryRef.current = true;
    const params = new URLSearchParams(location.search);
    const oidcCode = params.get("oidc_code");
    const errCode = params.get("oidc_error");
    const isLoggedOut = params.get("logged_out") === "1";
    const redirectParam = safeRedirectPath(params.get("redirect"));

    if (oidcCode || errCode || isLoggedOut) {
      window.history.replaceState({}, "", "/login");
    }
    if (isLoggedOut) {
      setLoggedOut(true);
    }
    if (errCode) {
      setOidcError(OIDC_ERROR_MESSAGES[errCode] ?? "单点登录失败，请稍后重试");
      return;
    }
    if (oidcCode) {
      setExchanging(true);
      exchangeOIDC(oidcCode).then((ok) => {
        setExchanging(false);
        if (ok) {
          navigate(redirectParam, { replace: true });
        } else {
          setOidcError("登录凭证已失效，请重新登录");
        }
      });
    }
  }, [location.search, exchangeOIDC, navigate]);

  // 加载当前端允许的认证方式。
  useEffect(() => {
    let active = true;
    api
      .authMethods()
      .then((res) => {
        if (active) setAuthConfig(res);
      })
      .catch(() => {
        if (active) {
          setAuthConfig({
            methods: ["local"],
            oidc: { enabled: false, display_name: "OIDC", login_url: "/api/registry/auth/oidc/login" },
          });
        }
      })
      .finally(() => {
        if (active) setConfigLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const methods = authConfig?.methods ?? [];
  const hasPassword = methods.includes("local") || methods.includes("ldap");
  const hasOIDC = methods.includes("oidc") && Boolean(authConfig?.oidc?.enabled);
  const oidcOnly = !configLoading && hasOIDC && !hasPassword;
  const oidcName = authConfig?.oidc?.display_name || "OIDC";
  const oidcLoginURL = authConfig?.oidc?.login_url || "/api/registry/auth/oidc/login";

  // 仅配置 OIDC 时，非主动退出且无回调异常则直接跳转至身份提供商。
  useEffect(() => {
    if (!initialized || !oidcOnly || user || exchanging || loggedOut || oidcError || autoRedirectedRef.current) {
      return;
    }
    autoRedirectedRef.current = true;
    setRedirecting(true);
    window.location.replace(buildOIDCLoginURL(oidcLoginURL, from));
  }, [initialized, oidcOnly, user, exchanging, loggedOut, oidcError, oidcLoginURL, from]);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setOidcError("");
    const ok = await login(username, password);
    if (ok) {
      navigate(from, { replace: true });
    } else {
      setPassword("");
    }
  }

  function startOIDCLogin() {
    setOidcError("");
    setRedirecting(true);
    window.location.assign(buildOIDCLoginURL(oidcLoginURL, from));
  }

  const displayError = oidcError || error;
  const passwordHint =
    methods.includes("local") && methods.includes("ldap")
      ? "支持本地账号或企业目录账号登录"
      : methods.includes("ldap")
        ? "使用企业目录账号登录"
        : "";

  return (
    <div className="flex min-h-screen items-center justify-center bg-muted/40 p-4">
      <Card className="w-96 p-6">
        <div className="mb-5 flex items-center gap-2">
          <Logo className="h-9 w-9" />
          <div>
            <h1 className="text-lg font-bold text-foreground">Prompts Glue</h1>
            <p className="text-xs text-muted-foreground">用户端门户</p>
          </div>
        </div>

        {!initialized || configLoading || exchanging || redirecting ? (
          <div className="flex flex-col items-center gap-3 py-8 text-sm text-muted-foreground">
            <Spinner />
            <span>
              {exchanging ? "正在完成登录…" : redirecting ? `正在跳转到 ${oidcName} 登录…` : "正在加载登录方式…"}
            </span>
          </div>
        ) : (
          <div className="space-y-4">
            {loggedOut && !displayError ? (
              <div className="rounded-md border border-border bg-muted/60 px-3 py-2 text-sm text-muted-foreground">
                您已安全退出登录
              </div>
            ) : null}

            {hasPassword ? (
              <form onSubmit={submit} className="space-y-3">
                {passwordHint ? <p className="text-xs text-muted-foreground">{passwordHint}</p> : null}
                <Input
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  placeholder="用户名或邮箱"
                  autoComplete="username"
                  required
                />
                <Input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="密码"
                  autoComplete="current-password"
                  required
                />
                {displayError ? <p className="text-sm text-red-600">{displayError}</p> : null}
                <Button type="submit" className="w-full" disabled={loading}>
                  {loading ? "登录中…" : "登录"}
                </Button>
              </form>
            ) : (
              displayError ? <p className="text-sm text-red-600">{displayError}</p> : null
            )}

            {hasPassword && hasOIDC ? (
              <div className="relative flex items-center py-1">
                <div className="flex-grow border-t border-border" />
                <span className="mx-3 shrink-0 text-xs text-muted-foreground">或选择其他方式</span>
                <div className="flex-grow border-t border-border" />
              </div>
            ) : null}

            {hasOIDC ? (
              <Button
                type="button"
                variant={hasPassword ? "outline" : "default"}
                className="w-full"
                onClick={startOIDCLogin}
                disabled={loading}
              >
                <LogIn className="h-4 w-4" />
                使用 {oidcName} 登录
              </Button>
            ) : null}

            {!hasPassword && !hasOIDC ? (
              <p className="text-sm text-red-600">当前没有可用的登录方式，请联系管理员</p>
            ) : null}
          </div>
        )}
      </Card>
    </div>
  );
}
