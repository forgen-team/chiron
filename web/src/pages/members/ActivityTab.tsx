import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { activityKeys, activityLine, gapsText, getActivity, sourceName, ACTIVITY_SOURCES, type ActivitySource } from "@/src/shared/api/activity";
import type { Member } from "@/src/shared/api/team";
import { Button, List, ListRow, ListSkeleton, Section } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { kstSlashDay } from "../today/todayFormat";
import { useScreenParams } from "./screen";
import { WorkTab } from "./WorkTab";

type Filter = "all" | ActivitySource;

/** 주소 `src` 검색어 → 거르기(모르는 값은 전체). */
export function activityFilterOf(value: string | null): Filter {
  return ACTIVITY_SOURCES.includes(value as ActivitySource) ? value as ActivitySource : "all";
}

/**
 * 활동 탭(시안 v5 member() activity): '활동' 패널 — 거르기 단추(전체·Slack·GitHub·Jira·1:1, 주소 `src`, push) ·
 * 시간순 줄(출처 점 · 한 줄 문장 · M/D 서울 시간, 1:1 은 강조, 링크가 있으면 새 탭) · 맨 아래 '볼 수 없는 곳: …'.
 * 시안에 없는 옛 일 탭(배분·만든 기능 피드백)은 그 아래 접힌 '더 보기 · 일 배분' 안에 그대로 둔다.
 */
export function ActivityTab({ member }: { member: Member }) {
  const t = useT();
  const { params, go } = useScreenParams();
  const filter = activityFilterOf(params.get("src"));
  const activity = useActivityQuery(member.id);
  const filters: { value: Filter; label: string }[] = [
    { value: "all", label: t("members.activity.all") },
    ...ACTIVITY_SOURCES.map((s) => ({ value: s, label: sourceName(s) })),
  ];
  return (
    <>
      <Section variant="card" title={t("members.activity.title")} description={t("members.activity.hint")}>
        <div className="flex flex-col gap-3">
          <div role="group" aria-label={t("members.activity.filter")} className="flex flex-wrap gap-2">
            {filters.map((f) => (
              <button key={f.value} type="button" aria-pressed={filter === f.value}
                onClick={() => go({ src: f.value === "all" ? null : f.value })}
                className={cn("inline-flex h-8 items-center gap-2 border px-3 text-xs",
                  filter === f.value ? "border-fg font-semibold text-fg" : "border-line text-fg-secondary hover:bg-canvas-hover")}>
                {f.value === "all" ? null : <SourceMark kind={f.value} />}
                {f.label}
              </button>
            ))}
          </div>
          <Timeline activity={activity} filter={filter} />
        </div>
      </Section>
      <MoreWork member={member} />
    </>
  );
}

function Timeline({ activity, filter }: { activity: ReturnType<typeof useActivityQuery>; filter: Filter }) {
  const t = useT();
  if (activity.isPending) { return <div aria-busy="true" aria-label={t("members.activity.list")}><ListSkeleton rows={4} /></div>; }
  if (activity.isError) {
    return <LoadError compact what={t("members.activity.what")} error={activity.error} onRetry={() => void activity.refetch()} retrying={activity.isFetching} />;
  }
  const items = activity.data.items.filter((it) => filter === "all" || it.source === filter);
  const gaps = gapsText(activity.data.gaps);
  return (
    <>
      {items.length === 0 ? <p className="text-sm text-fg-muted">{t("members.activity.empty")}</p> : (
        <List aria-label={t("members.activity.list")}>
          {items.map((it, i) => (
            <ListRow key={`${it.at}-${it.source}-${it.key ?? ""}-${i}`} title={activityLine(it)} emphasized={it.source === "m"}
              leading={<SourceMark kind={it.source} label={sourceName(it.source, it.host)} />}
              trailing={<span className="text-xs tabular-nums text-fg-muted">{kstSlashDay(it.at)}</span>}
              {...(it.url ? { href: it.url, external: true } : {})} />
          ))}
        </List>
      )}
      {gaps ? (
        <p className="flex items-start gap-2 border-t border-dashed border-line bg-canvas-subtle px-3 py-2 text-xs text-fg-secondary">
          <SourceMark kind="x" />
          <span>{gaps}</span>
        </p>
      ) : null}
    </>
  );
}

function useActivityQuery(memberId: string) {
  return useQuery({ queryKey: activityKeys.timeline(memberId), queryFn: () => getActivity(memberId) });
}

/** 접힌 '더 보기 · 일 배분'(기본 접힘): 옛 일 탭 내용 그대로. */
function MoreWork({ member }: { member: Member }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="flex flex-col gap-6">
      <Button variant="ghost" size="sm" className="self-start" aria-expanded={open} aria-controls={id} onClick={() => setOpen((o) => !o)}>
        {t(open ? "members.activity.less" : "members.activity.more")}
      </Button>
      {open ? <div id={id} className="flex flex-col gap-12"><WorkTab member={member} /></div> : null}
    </div>
  );
}
