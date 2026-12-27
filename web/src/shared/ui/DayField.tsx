import { useState, type ReactNode } from "react";
import { Button, DateField, fromISODay, toISODay, useUI, type CalendarDay } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";

interface DayFieldProps {
  label: ReactNode;
  /** 하루 단위 값 "YYYY-MM-DD"(비었으면 ""). 폼이 이미 들고 있는 문자열 그대로. */
  value: string;
  /** 고른 날 "YYYY-MM-DD"(지우면 ""). */
  onChange: (value: string) => void;
  /** 이 날("YYYY-MM-DD") 뒤는 고를 수 없다 — 달력에서 그 뒤 날은 꺼지고(키트 max), 그래도 들어오면 값은 그대로 두고 칸 아래에 알린다. */
  max?: string;
  /** 이 날("YYYY-MM-DD") 앞은 고를 수 없다(달력에서 꺼짐 — 키트 min). */
  min?: string;
  description?: string;
  required?: boolean;
  disabled?: boolean;
  /** 값이 있을 때 '날짜 지우기' 버튼을 둔다(비워도 되는 칸). */
  clearable?: boolean;
  /** 칸을 감싸는 div 클래스(배치용 — 너비는 DayField 가 정한다). */
  className?: string;
}

/**
 * 날짜 칸 — 디자인 킷 DateField(앱 언어로 날짜를 보여 준다)를 "YYYY-MM-DD" 문자열로 쓴다.
 * 브라우저 기본 날짜 칸(type="date")은 브라우저 언어를 따라 앱 언어와 어긋나서 쓰지 않는다.
 * 킷 달력은 고른 날을 다시 눌러도 비우지 않으므로, 비워도 되는 칸은 clearable 로 '날짜 지우기'를 둔다.
 * 너비는 어디서나 w-48(12rem) 하나 — 킷 칸은 감싼 상자 폭을 따라가서(최대 320px) 자리마다·값 유무마다 달라졌다.
 */
export function DayField({ label, value, onChange, max, min, description, required, disabled, clearable, className }: DayFieldProps) {
  const t = useT();
  const { messages } = useUI();
  const [tooLate, setTooLate] = useState(false);
  const maxDay = max ? fromISODay(max) : undefined;
  const pick = (day: CalendarDay | undefined) => {
    const next = day ? toISODay(day) : "";
    // "YYYY-MM-DD" 는 글자 순서가 날짜 순서와 같다.
    if (max && next && next > max) { setTooLate(true); return; }
    setTooLate(false);
    onChange(next);
  };
  return (
    <div className={cn("w-48 max-w-full", className)}>
      <DateField label={label} required={required} disabled={disabled} description={description} max={maxDay} min={min ? fromISODay(min) : undefined}
        value={value ? fromISODay(value) : undefined} onValueChange={pick}
        invalid={tooLate} errorMessage={tooLate && maxDay ? t("common.date.after_max", { day: messages.formatDay(maxDay) }) : undefined} />
      {clearable && !disabled && value ? (
        <Button variant="ghost" size="sm" className="mt-1" onClick={() => pick(undefined)}>{t("common.date.clear")}</Button>
      ) : null}
    </div>
  );
}
