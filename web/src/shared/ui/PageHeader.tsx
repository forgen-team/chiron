import type { ReactNode } from "react";
import { useResolvedPageActions, type ResolvedAction } from "@/src/app/pageActionsContext";
import { isWitems, shellHasActions } from "@/src/shared/config/runtime";
import { ActionMenu } from "./ActionMenu";

/**
 * 머리줄이 그릴 동작: 단독판은 전부, 셸이 setActions 를 가지면 없음, 구버전 셸이면 화면 동작만(설정 링크는 WitemsShell 이 본문 위에 둔다).
 */
export function useHeaderActions(): ResolvedAction[] {
  const actions = useResolvedPageActions();
  if (!isWitems()) { return actions; }
  if (shellHasActions()) { return []; }
  return actions.filter((a) => a.kind !== "settings");
}

/**
 * 화면 머리줄. 단독판: h1 + 페이지 동작(pageActionsFor + 화면이 넘긴 핸들러 — usePageActionHandlers).
 * Witems: 셸이 제목(h1)·동작을 그리므로(setTitle·setActions) 여기선 그리지 않는다 — 구버전 셸이면 동작만 여기서.
 * badge 는 제목 옆 상태 배지 1개("← → 제목 → 상태 배지 → 동작").
 */
export function PageHeader({ title, badge, children }: { title: string; badge?: ReactNode; children?: ReactNode }) {
  const witems = isWitems();
  const actions = useHeaderActions();
  const showActions = actions.length > 0;
  if (witems && !showActions && !children && !badge) { return null; }
  return (
    <div className="flex flex-wrap items-center gap-2">
      {witems ? null : <h1 id="screen-title" className="text-xl font-semibold tracking-tight">{title}</h1>}
      {badge}
      {children}
      {showActions ? <ActionMenu actions={actions} /> : null}
    </div>
  );
}
