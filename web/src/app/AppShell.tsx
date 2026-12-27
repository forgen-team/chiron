import { useMemo, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { Outlet, useLocation, useNavigate } from "react-router-dom";
import { getWeek, weekKeys, weekTodoCount } from "@/src/shared/api/week";
import { useT } from "@/src/shared/i18n";
import { AppFrame, type AppFrameProps } from "@forgen-team/ui";
import { toCommandItems, useCommandSpecs } from "./commands";
import { NAV_ITEMS } from "./nav";
import { RecordSheet } from "./RecordSheet";
import { DemoBadge } from "./ClaudeStatusBanner";
import { ConnectionBanner } from "./ConnectionBanner";
import { PendingDeleteWatcher } from "@/src/pages/members/useDeleteMember";
import type { ScreenWidth } from "@/src/shared/ui/Page";
import { useRegisteredPageWidth } from "./pageWidthContext";
import { useScrollMemory, windowScroller } from "./scrollMemory";
import { enteredFrom, sectionRootOf, useRememberSection } from "./sections";
import { TeamRail } from "./TeamRail";

/**
 * 지금 경로가 속한 구역(nav.items 의 to). 팀원 페이지(/members/:id…)는 들어온 구역을 그대로 표시한다(v5 2단 — 구역 → 팀원).
 * 메뉴에 없는 화면(근거 후보·연습 적중률·팀원 목록 등)은 현재 표시 없음.
 */
export function currentSection(pathname: string): string | undefined {
  const root = sectionRootOf(pathname) ?? (pathname.startsWith("/members/") ? enteredFrom().root : null);
  return NAV_ITEMS.find((item) => item.to === root)?.to;
}

/**
 * 단독판 틀(상단 바·섹션 탭 줄)에 화면 본문 폭(Page width)을 알린다 — 키트 AppFrame `contentWidth`(ui beta.21). ui beta.46 부터 바는 화면 폭으로 줄지 않고
 * 한 틀(1440 을 창 가운데 둔 왼쪽)에 머물러, 화면을 옮겨도 바·제목의 시작선이 같다(정책 20 §7 개정 3, 감사 M1).
 * chiron 의 Page 는 키트 Page 가 아니라서 "page"(키트 Page 가 알림) 대신, Page 가 등록한 폭을 그대로 넘긴다.
 * split(1440)은 키트 `width="today"`(같은 1440)가 맡고, 아직 등록 전이면 예전처럼 width 만 본다.
 */
export function frameContentWidth(width: ScreenWidth | null): AppFrameProps["contentWidth"] {
  return width && width !== "split" ? width : undefined;
}

/**
 * 단독판 틀 = 키트 AppFrame("단독판 (AppFrame)"): 상단 바(chiron · ⌘K) → 구역 탭(이번 주·1:1·약속·연결, 이번 주 = 처리할 것 배지) → 왼쪽 팀 목록 + 본문.
 * nav="top"(ui beta.54, ADR 0027 · policy/20 §2 개정 6): 화면마다 왼쪽 팀 목록을 쓰므로 옆 메뉴·서랍 대신 모든 폭에서 가로 구역 탭.
 * 섹션 화면(split)은 width "today"(1440)로 머리·배너·열이 같은 자리에서 멈춘다. ⌘K 팔레트는 AppFrame 이 건다(앱이 따로 두지 않음).
 * 페이지 동작·"설정"은 화면 머리줄(PageHeader)이 그린다. 기록 시트(?record=)는 어느 화면에서나 같은 하나.
 */
export function AppShell() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const navigateRef = useRef(navigate);
  navigateRef.current = navigate;
  const specs = useCommandSpecs(pathname);
  const commands = useMemo(() => toCommandItems(specs, (to) => navigateRef.current(to)), [specs]);
  // 이번 주 배지 = 이번 주 화면이 보여 주는 할 일 줄 수(같은 GET /week 캐시 · 같은 weekShown 목록). 보이는 줄이 없으면 배지도 없다.
  const week = useQuery({ queryKey: weekKeys.all, queryFn: getWeek });
  const badge = week.data ? weekTodoCount(week.data) : 0;
  const pageWidth = useRegisteredPageWidth();
  const t = useT();
  useRememberSection();
  useScrollMemory(windowScroller, true);
  const sections = NAV_ITEMS.map((item) => ({ value: item.to, label: t(item.label), href: item.to, count: item.to === "/" && badge > 0 ? badge : undefined }));
  return (
    <AppFrame nav="top" brand={{ name: "chiron", href: "/" }} sections={sections} sectionsLabel={t("app.frame.sections", { name: "chiron" })}
      current={currentSection(pathname)} commands={commands}
      width={pageWidth === "split" ? "today" : "default"} contentWidth={frameContentWidth(pageWidth)}>
      <div className="flex flex-col gap-4">
        <DemoBadge />
        <div className="flex min-w-0 gap-6">
          <TeamRail />
          <div className="flex min-w-0 flex-1 flex-col"><Outlet /></div>
        </div>
        <RecordSheet />
        <PendingDeleteWatcher />
        <ConnectionBanner />
      </div>
    </AppFrame>
  );
}
