import { cn } from "@/src/shared/lib/cn";

interface LevelChoiceProps {
  name: string;
  value: string;
  label: string;
  /** 칸의 툴팁이자 라디오의 aria-label(예: "기분 1 (나쁨)"). */
  title: string;
  checked: boolean;
  onPick: () => void;
}

/** 단계 하나(1~5·모름 칸 라디오). 고른 칸만 강조색 — 선택 표시. */
export function LevelChoice({ name, value, label, title, checked, onPick }: LevelChoiceProps) {
  return (
    <label title={title} className={cn("flex min-h-touch min-w-[2.75rem] cursor-pointer items-center justify-center border px-2 text-sm transition-colors duration-fast",
      "has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-focus has-[:focus-visible]:ring-offset-2 has-[:focus-visible]:ring-offset-canvas",
      checked ? "border-accent-solid bg-accent-subtle font-medium text-accent-text" : "border-line text-fg-secondary hover:bg-canvas-hover")}>
      <input type="radio" className="sr-only" name={name} value={value} aria-label={title} checked={checked} onChange={onPick} />
      {label}
    </label>
  );
}
