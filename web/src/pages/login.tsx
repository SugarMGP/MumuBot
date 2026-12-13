import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useNavigate, useSearchParams } from "react-router";
import { ApiError } from "@/api/client";
import { sessionApi } from "@/api/client-endpoints";
import { useTheme } from "@/app/theme-provider";
import dayScene from "@/assets/login-day.webp";
import nightScene from "@/assets/login-night.webp";
import { AdminIcon } from "@/components/admin/icons";
import { PreferenceSwitchers } from "@/components/admin/switchers";
import { toastApiError } from "@/components/admin/toast";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/form-controls";
import { Spinner } from "@/components/ui/spinner";
import { useSession } from "@/hooks/use-session";

function safeNext(value: string | null): string {
  if (!value || !value.startsWith("/") || value.startsWith("//")) {
    return "/admin";
  }
  return value;
}

export default function LoginPage() {
  const { t } = useTranslation();
  const { icon, resolved } = useTheme();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const session = useSession();
  const [key, setKey] = useState("");
  const [visible, setVisible] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const next = safeNext(searchParams.get("next"));

  if (session.isPending) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spinner className="size-6 text-muted-foreground" />
      </div>
    );
  }

  if (session.data?.enabled === false) {
    return (
      <div className="flex min-h-screen items-center justify-center px-6">
        <div className="absolute right-6 top-6">
          <PreferenceSwitchers />
        </div>
        <div className="admin-login-card w-full max-w-md rounded-2xl p-8 text-center">
          <h1 className="text-xl font-semibold text-foreground">
            {t("login.disabledTitle")}
          </h1>
          <p className="mt-3 text-sm leading-6 text-muted-foreground">
            {t("login.disabledBody")}
          </p>
        </div>
      </div>
    );
  }

  if (session.data?.authenticated) {
    return <Navigate to={next} replace />;
  }

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!key.trim() || submitting) return;
    setSubmitting(true);
    setError("");
    try {
      await sessionApi.login(key.trim());
      await queryClient.invalidateQueries({ queryKey: ["session"] });
      navigate(next, { replace: true });
    } catch (submitError) {
      if (submitError instanceof ApiError && submitError.code === "invalid_key") {
        setError(t("login.invalidKey"));
      } else {
        toastApiError(submitError);
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center px-6">
      <div className="absolute right-6 top-6">
        <PreferenceSwitchers />
      </div>
      <main className="admin-login-card login-spread overflow-hidden rounded-2xl">
        <img
          src={resolved === "dark" ? nightScene : dayScene}
          className="h-full w-full object-cover object-top"
          width={960}
          height={960}
          alt=""
        />
        <div className="login-content">
          <div className="flex items-center gap-3 text-lg font-semibold tracking-tight">
            <img src={icon} alt="" className="size-10 rounded-lg" />
            {t("common.appName")}
          </div>
          <h1 className="admin-page-title mt-8">{t("login.title")}</h1>
          <form className="mt-7 space-y-4" onSubmit={submit}>
            <div className="space-y-1.5">
              <Label htmlFor="admin-key">{t("login.adminKey")}</Label>
              <div className="relative">
                <Input
                  id="admin-key"
                  type={visible ? "text" : "password"}
                  autoComplete="current-password"
                  autoFocus
                  className="h-11 pr-12"
                  placeholder={t("login.placeholder")}
                  aria-invalid={Boolean(error)}
                  aria-describedby={error ? "login-error" : undefined}
                  value={key}
                  onChange={(event) => { setError(""); setKey(event.target.value); }}
                />
                <Button type="button" variant="ghost" size="icon-sm"
                  className="absolute right-1.5 top-1/2 -translate-y-1/2"
                  aria-label={t(visible ? "login.hideKey" : "login.showKey")}
                  onClick={() => setVisible(!visible)}>
                  <AdminIcon name={visible ? "eye-off" : "eye"} />
                </Button>
              </div>
              {error && <p id="login-error" role="alert" className="text-sm text-destructive">{error}</p>}
            </div>
            <Button
              type="submit"
              className="h-11 w-full"
              disabled={submitting || key.trim().length === 0}
            >
              {submitting ? <Spinner /> : null}
              {submitting ? t("login.submitting") : t("login.submit")}
            </Button>
          </form>
        </div>
      </main>
    </div>
  );
}
