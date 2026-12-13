import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { dashboardApi, identityApi } from "@/api/client-endpoints";
import { useTheme } from "@/app/theme-provider";
import dayScene from "@/assets/home-day.webp";
import nightScene from "@/assets/home-night.webp";
import { nextByPurpose, useLife } from "@/hooks/use-life";
import { AdminIcon } from "@/components/admin/icons";
import { PageSkeleton } from "@/components/admin/loading";
import { SectionCard } from "@/components/admin/section-card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { clampPercent, formatDateTime } from "@/lib/format";

const metrics = [
  { key: "conversations", icon: "conversations", to: "/admin/conversations", tone: "bg-info/10 text-info" },
  { key: "memories", icon: "memories", to: "/admin/memories", tone: "bg-primary/10 text-primary" },
  { key: "topics", icon: "topics", to: "/admin/topics", tone: "bg-secondary/10 text-secondary" },
  { key: "workers", icon: "tools", to: "/admin/life", tone: "bg-accent/10 text-accent" },
] as const;

export default function DashboardPage() {
  const { t } = useTranslation();
  const { resolved } = useTheme();
  const query = useQuery({ queryKey: ["dashboard"], queryFn: dashboardApi.get, refetchInterval: 15_000 });
  const life = useLife();
  const identity = useQuery({ queryKey: ["identity"], queryFn: identityApi.get });
  const [showAllEmotions, setShowAllEmotions] = useState(false);

  if (query.isPending) return <PageSkeleton />;
  if (!query.data) {
    return (
      <p className="text-sm text-muted-foreground">{t("common.loadFailed")}</p>
    );
  }
  const data = query.data;
  const mood = data.mood;
  const state = life.data?.state;
  const schedules = life.data?.schedules ?? [];
  const upcoming = [nextByPurpose(schedules, ["wake", "next"]), nextByPurpose(schedules, ["commitment"])]
    .filter((item) => item !== undefined)
    .sort((a, b) => Date.parse(a.next_run_at) - Date.parse(b.next_run_at));
  const visibleEmotions = showAllEmotions
    ? data.emotions
    : data.emotions.slice(0, 3);
  const values: Record<string, number | string> = {
    conversations: data.counts.active_conversations,
    memories: data.counts.active_memories,
    topics: data.counts.active_topics,
    workers: `${data.counts.running_workers} / ${data.counts.worker_count}`,
  };

  return (
    <div className="space-y-6">
      {(query.isRefetchError || life.isRefetchError) && (
        <p role="alert" className="text-sm text-destructive">{t("common.refreshFailed")}</p>
      )}
      <Card className="profile-cover">
        <img className="cover-scene" src={resolved === "dark" ? nightScene : dayScene} alt="" />
        <div className="cover-copy">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="admin-page-title [overflow-wrap:anywhere]">{identity.data?.name || t("common.appName")}</h1>
            {state && <Badge variant={state.awake ? "success" : "accent"}>
              <AdminIcon name={state.awake ? "sparkle" : "moon"} className="size-3.5" />
              {t(state.awake ? "life.awake" : "life.asleep")}
            </Badge>}
          </div>
          <p className="mt-3 text-base [overflow-wrap:anywhere]">
            {state ? state.activity || t("life.activityEmpty") : life.isError ? t("life.loadFailed") : t("common.refreshing")}
          </p>
          {mood && <div className="mt-5 grid max-w-md grid-cols-2 gap-6">
            {(["energy", "sociability"] as const).map((key) => {
              const value = Math.round(clampPercent(mood[key]));
              return (
                <div key={key}>
                  <div className="mb-2 flex justify-between text-sm font-medium">
                    {t(`dashboard.${key}`)}<span className="admin-number">{value}%</span>
                  </div>
                  <div className="h-1.5 overflow-hidden rounded-full bg-foreground/10" role="meter"
                    aria-label={t(`dashboard.${key}`)} aria-valuenow={value} aria-valuemin={0} aria-valuemax={100}>
                    <div className={`meter-fill h-full rounded-full ${key === "energy" ? "bg-secondary" : "bg-primary"}`} style={{ width: `${value}%` }} />
                  </div>
                </div>
              );
            })}
          </div>}
        </div>
      </Card>

      <section className="grid grid-cols-4 gap-4">
        {metrics.map((metric) => (
          <Link key={metric.key} to={metric.to} className="metric-link rounded-xl border border-border bg-card shadow-card">
            <div className="admin-card-pad-compact flex items-center gap-2 xl:gap-3">
              <span
                className={`admin-icon-tile size-8 xl:size-10 ${metric.tone}`}
              >
                <AdminIcon name={metric.icon} className="size-5" />
              </span>
              <div>
                <div className="admin-caption-text text-muted-foreground">
                  {t(`dashboard.metrics.${metric.key}`)}
                </div>
                <div className="admin-metric-value mt-1 text-xl text-foreground">
                  {values[metric.key]}
                </div>
              </div>
            </div>
          </Link>
        ))}
      </section>

      <div className="overview-grid">
        <SectionCard
          title={t("dashboard.currentEmotions")}
          actions={<span className="text-xs text-muted-foreground">{t("dashboard.emotionCount", { count: data.emotions.length })}</span>}
        >
          <div>
            {mood?.last_reason && (
              <p className="mb-3 flex items-center gap-2 rounded-lg bg-primary/5 px-3 py-3 text-sm [overflow-wrap:anywhere]">
                <AdminIcon name="mood" className="size-4 shrink-0 text-primary" />{mood.last_reason}
              </p>
            )}
            {data.emotions_error ? (
              <div className="space-y-2">
                <p className="text-xs text-destructive">
                  {t("dashboard.emotionsError")}
                </p>
                <Button
                  variant="ghost"
                  size="xs"
                  onClick={() => void query.refetch()}
                >
                  {t("dashboard.retryEmotions")}
                </Button>
              </div>
            ) : data.emotions.length === 0 ? (
              <p className="text-xs text-muted-foreground">
                {t("dashboard.noEmotions")}
              </p>
            ) : (
              <div className="divide-y divide-border">
                {visibleEmotions.map((emotion) => (
                  <div
                    key={emotion.id}
                    className="space-y-1.5 py-3 [overflow-wrap:anywhere]"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge className="max-w-full whitespace-normal break-words text-left">
                        {emotion.kind}
                      </Badge>
                      <Badge variant="outline">
                        {t(`enums.emotionStrength.${emotion.strength_band}`, {
                          defaultValue: emotion.strength_band,
                        })}
                      </Badge>
                    </div>
                    <p className="text-sm leading-6 whitespace-pre-wrap break-words">
                      <span className="text-muted-foreground">
                        {t("dashboard.emotionFact")}
                      </span>
                      {emotion.fact}
                    </p>
                    <p className="text-sm leading-6 whitespace-pre-wrap break-words">
                      <span className="text-muted-foreground">
                        {t("dashboard.emotionReason")}
                      </span>
                      {emotion.reason}
                    </p>
                    <time className="block text-xs text-muted-foreground">
                      {t("dashboard.emotionUpdatedAt", {
                        time: formatDateTime(emotion.updated_at),
                      })}
                    </time>
                  </div>
                ))}
                {data.emotions.length > 3 ? (
                  <Button
                    variant="ghost"
                    size="xs"
                    aria-expanded={showAllEmotions}
                    onClick={() => setShowAllEmotions((value) => !value)}
                  >
                    {showAllEmotions
                      ? t("dashboard.collapseEmotions")
                      : t("dashboard.expandEmotions", {
                          count: data.emotions.length - 3,
                        })}
                  </Button>
                ) : null}
              </div>
            )}
          </div>
        </SectionCard>

        <div className="grid min-w-0 gap-4">
          <SectionCard title={t("dashboard.upcoming")} actions={
            <Link to="/admin/life" className="inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline">
              {t("dashboard.openLife")}<AdminIcon name="arrow-right" className="size-4" />
            </Link>
          }>
            {upcoming.map((item) => (
              <div className="flex items-start gap-3" key={item.id}>
                <AdminIcon name={item.purpose === "wake" ? "moon" : "calendar"} className="mt-0.5 size-4 shrink-0 text-primary" />
                <div className="min-w-0">
                  <time className="text-xs font-medium text-muted-foreground" dateTime={item.next_run_at}>{formatDateTime(item.next_run_at)}</time>
                  <p className="mt-1 text-sm leading-6 [overflow-wrap:anywhere]">{item.text}</p>
                </div>
              </div>
            ))}
            {!upcoming.length && <p className="text-sm text-muted-foreground">
              {t(life.isPending ? "common.refreshing" : life.isError ? "life.loadFailed" : "life.nextNone")}
            </p>}
          </SectionCard>
          <SectionCard
            title={t("dashboard.runtime")}
            actions={
              <AdminIcon
                name="connection"
                className={
                  data.runtime.connected
                    ? "size-5 text-secondary"
                    : "size-5 text-destructive"
                }
              />
            }
          >
            <div className="divide-y divide-border text-sm">
              {[
                {
                  label: t("dashboard.onebot"),
                  value: (
                    <Badge
                      variant={
                        data.runtime.connected ? "success" : "destructive"
                      }
                    >
                      {data.runtime.connected
                        ? t("enums.connection.connected")
                        : t("enums.connection.disconnected")}
                    </Badge>
                  ),
                },
                {
                  label: t("dashboard.botAccount"),
                  value: <code className="text-xs">{data.runtime.self_id}</code>,
                },
                {
                  label: t("dashboard.mcpTools"),
                  value: data.runtime.mcp_tool_count,
                },
              ].map((row) => (
                <div
                  key={row.label}
                  className="flex items-center justify-between py-2.5"
                >
                  <span className="admin-label-text text-muted-foreground">
                    {row.label}
                  </span>
                  <span className="admin-body-text">{row.value}</span>
                </div>
              ))}
            </div>
            <Link className="inline-flex items-center gap-1 self-start text-sm text-primary hover:underline" to="/admin/system">
              {t("dashboard.allStatus")}<AdminIcon name="arrow-right" className="size-4" />
            </Link>
          </SectionCard>
        </div>
      </div>
    </div>
  );
}
