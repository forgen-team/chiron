import { useEffect, useRef } from "react";
import { Link, Navigate, Outlet, useLocation, useNavigate } from "react-router-dom";
import { CommandPalette } from "@forgen-team/ui";
import { toCommandItems, useCommandSpecs } from "@/src/app/commands";
import { onSettingsScreen, settingsLabel } from "@/src/app/pageActions";
import { useResolvedPageActions } from "@/src/app/pageActionsContext";
import { useRegisteredPageWidth } from "@/src/app/pageWidthContext";
import { ConnectionBanner } from "@/src/app/ConnectionBanner";
import { RecordSheet } from "@/src/app/RecordSheet";
import { PendingDeleteWatcher } from "@/src/pages/members/useDeleteMember";
import { useScreenTitle } from "@/src/app/screenTitle";
import { useRememberSection } from "@/src/app/sections";
import { scrollerOf, useScrollMemory } from "@/src/app/scrollMemory";
import { TeamRail } from "@/src/app/TeamRail";
import { shellHasActions, shellHasCommands, witemsRuntime, type ShellAction } from "@/src/shared/config/runtime";
import { useShellBadges, useShellCommands } from "./shellSync";

/**
 * 셸 안에서의 앱 틀: Witems 가 상단 바·섹션 메뉴(nav.items 3개)·여백·제목을 맡으므로 본문만 둔다.
 * 제목은 ctx.setTitle(useScreenTitle), 페이지 동작은 셸이 ctx.setActions 를 가지면 화면 동작 → "chiron 설정" → 위험 동작 순.
 * 구버전 셸이면 동작을 보내지 않고 본문 위에 설정 링크를 두며, 화면 동작은 각 화면 머리줄(PageHeader)이 그린다.
 * ⌘K 명령·섹션 배지도 여기서 셸에 넘긴다(shellSync). 기록 시트(?record=)는 어느 화면에서나 같은 하나.
 */
export function WitemsShell() {
  const { pathname, search } = useLocation();
  const title = useScreenTitle();
  const navigate = useNavigate();
  const root = useRef<HTMLDivElement>(null);
  useRememberSection();
  useScrollMemory(() => scrollerOf(root.current));

  useEffect(() => {
    witemsRuntime()?.setTitle(title);
  }, [title]);

  // useResolvedPageActions 는 주소·등록된 핸들러가 바뀔 때만 새 목록을 준다 — 그때만 셸에 다시 넘긴다.
  const actions = useResolvedPageActions();
  useEffect(() => {
    if (!shellHasActions()) { return; }
    const shell: ShellAction[] = actions.map((a) => ({ id: a.id, label: a.label, icon: a.icon, href: a.href, kind: a.kind, danger: a.danger, onSelect: a.onSelect }));
    witemsRuntime()?.setActions?.(shell);
  }, [actions]);
  // 화면(Page)이 쓰는 폭 이름 — 셸 머리줄(제목·동작)이 본문 폭에서 끝나게 넘긴다("화면 폭"). 화면이 없으면 null.
  const pageWidth = useRegisteredPageWidth();
  useEffect(() => {
    witemsRuntime()?.setPageWidth?.(pageWidth);
  }, [pageWidth]);
  const commands = useCommandSpecs(pathname);
  useShellCommands(commands);
  useShellBadges();

  // D8 이전 오늘 주소("#/today" 북마크 → "/today")는 섹션 메뉴의 오늘("/")로 바꿔 적는다(한 릴리스).
  if (pathname === "/today") { return <Navigate to={{ pathname: "/", search }} replace />; }

  return (
    <div ref={root} className="flex min-w-0 flex-col gap-4">
      {shellHasActions() || onSettingsScreen(pathname) ? null : (
        <Link to="/settings" className="self-end text-sm text-fg-secondary hover:text-fg">{settingsLabel()}</Link>
      )}
      {/* ⌘K 는 셸 통합 검색이 맡는다 — setCommands 가 없는 구버전 셸에서만 앱 ⌘K. */}
      {shellHasCommands() ? null : <CommandPalette commands={toCommandItems(commands, (to) => navigate(to))} />}
      <div className="flex min-w-0 flex-1 gap-6">
        <TeamRail />
        <div className="flex min-w-0 flex-1 flex-col"><Outlet /></div>
      </div>
      <RecordSheet />
      <PendingDeleteWatcher />
      <ConnectionBanner />
    </div>
  );
}
