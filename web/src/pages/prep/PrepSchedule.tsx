import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { scenarioKeys, setPrepSchedule, type PrepCalendar, type PrepResult } from "@/src/shared/api/scenarios";
import { todayKeys } from "@/src/shared/api/signals";
import { teamKeys } from "@/src/shared/api/team";
import { kstDateTime, kstTime, storedDay } from "@/src/shared/lib/format";
import { isPastDay } from "@/src/shared/lib/meetingDay";
import { Button } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DayField } from "@/src/shared/ui/DayField";
import { useT } from "@/src/shared/i18n";

interface PrepScheduleProps {
  memberId: string;
  scheduledAt: string | null;
  /** 칸 이름(면담 준비 "면담 날짜", 후보 확인 끝 "다음 면담 날짜") */
  label?: string;
  /** 붙어 있는 캘린더 1:1(캘린더 연결) */
  calendar?: PrepCalendar | null;
  onSaved?: (res: PrepResult) => void;
}

/**
 * 면담 날짜 넣기·바꾸기·지우기(R2, meetings.scheduled_at). 지난 날은 '지남'만 보이고 신호는 만들지 않는다.
 * 대상은 그 팀원의 준비 중인 면담(planned) — 없으면 서버가 만든다(다음 면담 날짜 정하기).
 */
export function PrepSchedule({ memberId, scheduledAt, label: givenLabel, calendar, onSaved }: PrepScheduleProps) {
  const t = useT();
  const label = givenLabel ?? t("prep.schedule.label");
  const queryClient = useQueryClient();
  const [day, setDay] = useState(scheduledAt?.slice(0, 10) ?? "");
  const save = useMutation({
    mutationFn: (value: string | null) => setPrepSchedule(memberId, value),
    onSuccess: async (res: PrepResult) => {
      queryClient.setQueryData(scenarioKeys.prep(memberId), res);
      setDay(res.prep?.scheduledAt?.slice(0, 10) ?? "");
      onSaved?.(res);
      // 팀원 상세·목록·오늘의 '다음 면담'도 새 값으로.
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: teamKeys.member(memberId) }),
        queryClient.invalidateQueries({ queryKey: teamKeys.members }),
        queryClient.invalidateQueries({ queryKey: todayKeys.all }),
      ]);
    },
  });
  const submit = (e: FormEvent) => { e.preventDefault(); if (day) { save.mutate(day); } };
  const changed = day !== (scheduledAt?.slice(0, 10) ?? "");
  return (
    <form aria-label={label} onSubmit={submit} className="flex flex-wrap items-center gap-2 text-sm print:hidden">
      <DayField label={label} value={day} onChange={setDay} />
      <Button type="submit" variant="secondary" loading={save.isPending && save.variables !== null} disabled={!day || !changed}>{scheduledAt ? t("prep.schedule.change") : t("prep.schedule.save")}</Button>
      {scheduledAt ? (
        <Button variant="ghost" loading={save.isPending && save.variables === null} disabled={save.isPending && save.variables !== null} onClick={() => save.mutate(null)}>{t("prep.schedule.clear")}</Button>
      ) : null}
      <span className="text-fg-secondary" data-testid="prep-scheduled">
        {scheduledAt ? (isPastDay(scheduledAt) ? t("prep.schedule.past", { day: storedDay(scheduledAt) }) : storedDay(scheduledAt)) : t("prep.schedule.none")}
        {calendar && !calendar.conflict ? ` · ${t("prep.schedule.calendar", { time: kstTime(calendar.start) })}` : null}
      </span>
      {calendar?.conflict ? (
        <span className="w-full text-warning" data-testid="prep-calendar-conflict">{t("prep.schedule.conflict", { when: kstDateTime(calendar.start) })}</span>
      ) : null}
      <SaveError error={save.error} className="w-full" />
    </form>
  );
}
