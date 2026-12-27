import { useId } from "react";
import { Switch } from "@forgen-team/ui";
import { cn } from "@/src/shared/lib/cn";

interface SwitchRowProps {
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  /** 줄 클래스에 덧씌운다(예: 그리드 안 "sm:col-span-2"). */
  className?: string;
  /** 레이블 클래스(바꿔 씀). 기본은 폼 칸 레이블과 같은 "text-sm font-medium text-fg". */
  labelClassName?: string;
}

/** 레이블 + 스위치 한 줄(켜기·끄기는 체크박스 대신 Switch). */
export function SwitchRow({ label, checked, onChange, disabled, className, labelClassName = "text-sm font-medium text-fg" }: SwitchRowProps) {
  const labelId = useId();
  // @forgen-team/ui Switch(SEED)는 숨은 input 의 id 를 스스로 정하므로 레이블은 aria-labelledby 로 잇는다.
  return (
    <div className={cn("flex min-h-touch items-center justify-between gap-3", className)}>
      <span id={labelId} className={cn("min-w-0 flex-1", labelClassName)}>{label}</span>
      {/* 키트 Switch(.fg-switch)는 width:100% 라 그대로 두면 줄 폭을 다 가져가 레이블이 좁은 칸에서 꺾인다("Write with / AI").
          스위치를 제 폭만 쓰는 칸에 넣어 레이블이 남은 폭을 다 쓰게 한다. */}
      <span className="shrink-0">
        <Switch checked={checked} disabled={disabled} onCheckedChange={onChange} inputProps={{ "aria-labelledby": labelId }} />
      </span>
    </div>
  );
}
