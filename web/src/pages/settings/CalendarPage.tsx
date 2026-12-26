import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { calendarErrorText, calendarKeys, getCalendarStatus, putCalendarSettings, type CalendarStatus } from "@/src/shared/api/calendar";
import { todayKeys } from "@/src/shared/api/signals";
import { useT } from "@/src/shared/i18n";
import { kstAgo, kstDateTime, storedDay } from "@/src/shared/lib/format";
import { List, ListRow, Section, Switch, useConfirm } from "@forgen-team/ui";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { SaveError } from "@/src/shared/ui/SaveError";
import { rich } from "./rich";

const enc = encodeURIComponent;

/** 설정 › 캘린더 연결(019): 켜기·연결 상태·마지막 동기화·매칭 안 된 1:1 · 날짜가 다른 면담 · 사용자가 할 일 단계. */
export function CalendarPage() {
  const status = useQuery({ queryKey: calendarKeys.status, queryFn: getCalendarStatus });
  const t = useT();
  return (
    <Page title={t("app.title.calendar")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read">
      {status.isPending ? <PageSkeleton /> : null}
      {status.isError ? <LoadError error={status.error} onRetry={() => void status.refetch()} retrying={status.isFetching} /> : null}
      {status.data ? <Body status={status.data} /> : null}
    </Page>
  );
}

function stateText(s: CalendarStatus, t: ReturnType<typeof useT>): string {
  if (!s.enabled) { return t("settings.calendar.off"); }
  const error = calendarErrorText(s.error);
  if (error) { return error; }
  return s.syncedAt ? t("settings.calendar.connected", { count: s.events }) : t("settings.calendar.on_no_sync");
}

function Body({ status: s }: { status: CalendarStatus }) {
  const queryClient = useQueryClient();
  const confirm = useConfirm();
  const t = useT();
  const save = useMutation({
    mutationFn: putCalendarSettings,
    onSuccess: async (next) => {
      queryClient.setQueryData(calendarKeys.status, next);
      await Promise.all([queryClient.invalidateQueries({ queryKey: todayKeys.all }), queryClient.invalidateQueries({ queryKey: ["prep"] })]);
    },
  });
  async function toggle(on: boolean) {
    if (!on && !(await confirm({ title: t("settings.calendar.off_title"), description: t("settings.calendar.off_desc"), confirmLabel: t("settings.turn_off"), tone: "danger" }))) { return; }
    save.mutate(on);
  }
  return (
    <>
      <Section title={t("settings.calendar.section")}>
        <div className="flex flex-col gap-3">
          <List aria-label={t("settings.calendar.status_list")}>
            <ListRow title={t("app.title.calendar")} meta={stateText(s, t)} metaLines={2}
              trailing={<Switch checked={s.enabled} disabled={save.isPending} onCheckedChange={(on) => void toggle(on)} inputProps={{ "aria-label": t("app.title.calendar") }} />} />
            {s.enabled ? (
              <>
                <ListRow title={t("settings.calendar.last_sync")} meta={s.syncedAt ? `${kstAgo(s.syncedAt)} · ${kstDateTime(s.syncedAt)}` : t("settings.not_yet")} />
                <ListRow title={t("settings.calendar.unmatched")} meta={t("settings.calendar.unmatched_meta", { count: s.unmatched })} metaLines={2} />
                {s.membersWithoutEmail > 0 ? (
                  <ListRow title={t("settings.calendar.no_email")} meta={t("settings.calendar.no_email_meta", { count: s.membersWithoutEmail })} href="/members" />
                ) : null}
              </>
            ) : null}
          </List>
          <SaveError error={save.error} />
        </div>
      </Section>
      {s.conflicts.length > 0 ? (
        <Section title={t("settings.calendar.conflicts")} description={t("settings.calendar.conflicts_desc")}>
          <List aria-label={t("settings.calendar.conflicts_list")}>
            {s.conflicts.map((c) => (
              <ListRow key={c.meetingId} href={`/members/${enc(c.memberId)}/meetings/${enc(c.meetingId)}?step=prep`}
                title={t("settings.calendar.conflict_title", { name: c.memberName, day: storedDay(c.scheduledAt) })} meta={t("settings.calendar.conflict_meta", { time: kstDateTime(c.calendarStart) })} />
            ))}
          </List>
        </Section>
      ) : null}
      <Section title={t("settings.calendar.how")}>
        <ol aria-label={t("settings.calendar.steps")} className="flex list-decimal flex-col gap-2 pl-4 text-sm text-fg-secondary">
          <li>{rich(t("settings.calendar.step1"), { cmd: <code>chiron collect slack --setup</code> })}</li>
          <li>{t("settings.calendar.step2")}</li>
          <li>{rich(t("settings.calendar.step3"), { scope: <code>calendar.events.readonly</code> })}</li>
          <li>{t("settings.calendar.step4")}</li>
          <li>{rich(t("settings.calendar.step5"), { cmd: <code>{t("settings.calendar.step5_cmd")}</code>, file: <code>google-calendar.json</code> })}</li>
          <li>{rich(t("settings.calendar.step6"), { cmd: <code>chiron collect slack --install-agent</code> })}</li>
          <li>{t("settings.calendar.step7")}</li>
          <li>{t("settings.calendar.step8")}</li>
        </ol>
      </Section>
    </>
  );
}
