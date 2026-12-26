import type { ReactNode } from "react";
import { List, TodayBundle } from "@forgen-team/ui";

/** 묶음당 보이는 행 수(행 최대 3). 넘치면 묶음 머리 "모두 보기". */
export const BUNDLE_ROWS = 3;

interface BundleProps {
  name: string;
  /** 묶음 머리의 개수(없으면 숨김) */
  count?: number;
  /** 개수 대신 머리에 쓸 글자("3가지") */
  label?: string;
  /** 머리 오른쪽 끝 링크 — 행이 넘칠 때만(always 면 늘) */
  more?: { label: string; to: string; always?: boolean };
  /** 행(ListRow). BUNDLE_ROWS 개까지만 보인다 */
  rows: ReactNode[];
}

/**
 * 오늘 상자 안의 묶음 — 키트 TodayBundle(머리 한 줄 + 행). 앱 안에서는 묶음 이름이 머리 맨 앞(굵게) 자리에 온다.
 */
export function Bundle({ name, count, label, more, rows }: BundleProps) {
  const showMore = more && (more.always || rows.length > BUNDLE_ROWS);
  return (
    <TodayBundle source={name} label={label ?? (count !== undefined ? String(count) : "")} more={showMore ? { label: more.label, href: more.to } : undefined}>
      <List>{rows.slice(0, BUNDLE_ROWS)}</List>
    </TodayBundle>
  );
}
