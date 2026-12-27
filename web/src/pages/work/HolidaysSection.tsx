import { useState, type FormEvent } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { errorMessage } from "@/src/shared/api/client";
import { addHoliday, deleteHoliday, listHolidays, workKeys, type Holiday } from "@/src/shared/api/work";
import { getLang, useT } from "@/src/shared/i18n";
import { storedDay } from "@/src/shared/lib/format";
import { Button, List, ListRow, Section, TextField, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RowItem } from "@/src/shared/ui/RowItem";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DayField } from "@/src/shared/ui/DayField";
import { Loading, useInvalidateWork } from "./shared";
import { useInPlaceEdit } from "./useInPlaceEdit";
import { RowMenu } from "@/src/shared/ui/RowMenu";

const WEEKDAYS = "일월화수목금토";

/** "12월 25일 목요일" / "Thursday, Dec 25" — 하루 단위 값("2026-12-25")이라 시간대를 바꾸지 않는다. */
function dayText(date: string): string {
  const day = new Date(`${date.slice(0, 10)}T00:00:00Z`);
  if (getLang() === "en") {
    return `${new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "long" }).format(day)}, ${storedDay(date)}`;
  }
  const weekday = WEEKDAYS[day.getUTCDay()] ?? "";
  return `${storedDay(date)} ${weekday}요일`;
}

/**
 * 공휴일(옛 설정 › 공휴일, "주말·공휴일 0"): 여기 적은 날은 모든 팀원의 비근무일 — 계획·가용 시간에 바로 반영된다.
 * 나라 공휴일 목록을 앱에 넣지 않는다: 외부 데이터에 기대지 않고, 회사 휴무일도 같은 방식으로 적는다. 삭제는 되돌리기 토스트.
 */
export function HolidaysSection() {
  const holidays = useQuery({ queryKey: workKeys.holidays, queryFn: listHolidays });
  const t = useT();
  let body;
  if (holidays.isPending) {
    body = <Loading />;
  } else if (holidays.isError) {
    body = <LoadError compact what={t("work.holidays_what")} error={holidays.error} onRetry={() => void holidays.refetch()} />;
  } else {
    body = (
      <>
        {holidays.data.length === 0 ? null : (
          <List aria-label={t("work.holidays")}>
            {holidays.data.map((h) => <HolidayRow key={h.date} holiday={h} />)}
          </List>
        )}
        <HolidayForm />
      </>
    );
  }
  // 상자 없이 제목 + 선. 비어 있으면 상태 한 줄만 — 아래 추가 폼이 곧 다음 행동이다.
  const empty = holidays.data?.length === 0;
  return <Section title={t("work.holidays")} description={empty ? t("work.holidays_empty") : undefined}>{body}</Section>;
}

function HolidayRow({ holiday: h }: { holiday: Holiday }) {
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const [date, setDate] = useState(h.date.slice(0, 10));
  const [name, setName] = useState(h.name);
  const edit = useInPlaceEdit(() => { setDate(h.date.slice(0, 10)); setName(h.name); });
  const label = h.name || dayText(h.date);
  const restore = useMutation({
    mutationFn: () => addHoliday({ date: h.date.slice(0, 10), name: h.name }),
    onSuccess: () => invalidate(),
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  // 토스트·되돌리기는 훅 단의 onSuccess 에서 건다: 목록이 새로 그려지면 이 행이 사라져 mutate() 의 콜백은 못 쓴다.
  const remove = useMutation({
    mutationFn: () => deleteHoliday(h.date.slice(0, 10)),
    onSuccess: () => {
      toast.undo(t("work.holiday_removed", { label }), () => restore.mutate());
      return invalidate();
    },
  });
  // 날짜를 바꾸면 새 날짜를 더하고 옛 날짜를 뺀다. 날짜가 같으면 더하기가 이름 바꾸기가 된다(서버).
  const save = useMutation({
    mutationFn: async () => {
      await addHoliday({ date, name: name.trim() });
      if (date !== h.date.slice(0, 10)) { await deleteHoliday(h.date.slice(0, 10)); }
    },
    onSuccess: async () => { await invalidate(); edit.close(); },
  });
  const submit = (e: FormEvent) => { e.preventDefault(); if (date) { save.mutate(); } };
  if (edit.editing) {
    // 폼 시작선을 행 글자 시작선(ListRow 안쪽 여백 --space-4)에 맞춘다(G4).
    return (
      <RowItem className="px-[var(--space-4)]">
        <form {...edit.formProps} aria-label={t("work.edit_of", { label: h.name || dayText(h.date) })} onSubmit={submit} className="flex flex-wrap items-start gap-2">
          <DayField label={t("work.date")} required value={date} onChange={setDate} />
          <TextField label={t("work.name_optional")} className="min-w-[10rem] flex-1" value={name} onValueChange={({ value }) => setName(value)} inputProps={{ maxLength: 40 }} />
          <Button type="submit" variant="secondary" className="mt-6" disabled={!date} loading={save.isPending}>{t("work.save")}</Button>
          <Button variant="ghost" className="mt-6" onClick={edit.cancel}>{t("common.cancel")}</Button>
        </form>
        <SaveError error={save.error} />
      </RowItem>
    );
  }
  const erase = () => remove.mutate();
  return (
    <>
      <ListRow title={label} onClick={edit.open} liProps={edit.rowProps} meta={h.name ? dayText(h.date) : undefined}
        trailing={(
          <RowMenu label={t("work.more_of", { name: label })} items={[
            { key: "edit", label: t("work.edit"), onSelect: edit.open },
            { key: "delete", label: t("work.delete"), danger: true, leaves: true, onSelect: erase },
          ]} />
        )} />
      {remove.error ? <li><SaveError error={remove.error} /></li> : null}
    </>
  );
}

/** 목록 아래 인라인 추가: 날짜 + 이름(선택) + 추가. */
function HolidayForm() {
  const invalidate = useInvalidateWork();
  const [date, setDate] = useState("");
  const [name, setName] = useState("");
  const t = useT();
  const add = useMutation({ mutationFn: () => addHoliday({ date, name: name.trim() }), onSuccess: async () => { setDate(""); setName(""); await invalidate(); } });
  const submit = (e: FormEvent) => { e.preventDefault(); if (date) { add.mutate(); } };
  return (
    <form aria-label={t("work.holiday_add")} onSubmit={submit} className="mt-3 flex flex-wrap items-end gap-2">
      <DayField label={t("work.date")} required value={date} onChange={setDate} />
      <TextField label={t("work.name_optional")} className="min-w-[10rem] max-w-xs flex-1" placeholder={t("work.holiday_placeholder")} value={name} onValueChange={({ value }) => setName(value)} inputProps={{ maxLength: 40 }} />
      <Button type="submit" variant="secondary" disabled={!date} loading={add.isPending}>{t("work.add")}</Button>
      <SaveError error={add.error} className="w-full" />
    </form>
  );
}
