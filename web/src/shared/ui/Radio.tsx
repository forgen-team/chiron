import type { InputHTMLAttributes, ReactNode } from "react";
import { cn } from "@/src/shared/lib/cn";

interface RadioProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "onChange" | "className"> {
  label: ReactNode;
  checked: boolean;
  onChange: () => void;
  /** 레이블 줄 클래스 — 기본(44px 줄, 간격 2, 본문색) 위에 덧씌운다(cn). */
  className?: string;
  /** 동그라미 클래스(예: "h-4 w-4 accent-accent-solid"). 없으면 브라우저 기본 크기. */
  inputClassName?: string;
}

/**
 * 라디오 한 개(레이블 + 동그라미, 44px 터치). 키트에 라디오가 없어 chiron 쪽에 둔다.
 * 묶음은 부르는 쪽이 `<fieldset><legend>` 로 감싼다 — 묶음마다 줄 배치가 달라서.
 */
export function Radio({ label, onChange, className, inputClassName, ...input }: RadioProps) {
  return (
    <label className={cn("flex min-h-touch items-center gap-2 text-fg", className)}>
      <input type="radio" className={inputClassName} onChange={() => onChange()} {...input} />{label}
    </label>
  );
}
