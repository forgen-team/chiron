import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { listMembers, teamKeys, type Member } from "@/src/shared/api/team";
import { useT } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { shortDay } from "@/src/pages/meetings/meetingSteps";

/** 지금 주소가 가리키는 팀원 id(/members/:id…), 없으면 null. */
export function openMemberId(pathname: string): string | null {
  const m = /^\/members\/([^/]+)/.exec(pathname);
  return m ? decodeURIComponent(m[1]) : null;
}

/**
 * 왼쪽 팀 목록(v5): 함께 일하는 팀원 이름 · 다음 1:1. 누르면 그 사람 페이지(사람 탭)로 간다(같은 팀원 페이지 안이면 다른 팀원으로).
 * 구역 메뉴는 단독판 섹션 탭·Witems 셸 메뉴가 맡고, 이 목록은 두 모드 모두 본문 왼쪽에 둔다(넓은 화면만 — 좁으면 팀원 목록 화면).
 * 팀원 목록 화면(/members)에서는 본문이 같은 목록이라 그리지 않는다(빈 자리만 — 시작선 고정).
 */
export function TeamRail() {
  const t = useT();
  const { pathname } = useLocation();
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const open = openMemberId(pathname);
  // 팀원 목록 화면은 본문이 같은 목록이라 그리지 않되, 자리(폭)는 남겨 화면을 옮겨도 시작선이 움직이지 않게 한다.
  if (pathname === "/members") { return <div aria-hidden="true" className="hidden w-48 shrink-0 lg:block" />; }
  const active = (members.data ?? []).filter((m) => m.archivedAt === null);
  return (
    <nav aria-label={t("app.nav.team")} className="sticky top-4 hidden w-48 shrink-0 flex-col gap-1 self-start lg:flex">
      <RouterLink href="/members" className="px-2 pb-1 text-xs font-medium text-fg-secondary hover:text-fg">{t("app.nav.team")}</RouterLink>
      <ul className="flex flex-col">
        {active.map((m) => <RailRow key={m.id} member={m} current={m.id === open} />)}
      </ul>
      <RouterLink href="/members?new=1" className="px-2 pt-1 text-sm text-accent-text hover:underline">+ {t("app.nav.team_add")}</RouterLink>
    </nav>
  );
}

function RailRow({ member, current }: { member: Member; current: boolean }) {
  const next = member.nextMeetingAt ? shortDay(member.nextMeetingAt) : null;
  return (
    <li>
      <RouterLink href={`/members/${encodeURIComponent(member.id)}`} aria-current={current ? "page" : undefined}
        className={cn("flex min-h-touch items-center justify-between gap-2 px-2 text-sm hover:bg-canvas-hover",
          current ? "bg-canvas-subtle font-medium text-fg" : "text-fg-secondary")}>
        <span className="min-w-0 truncate">{member.displayName}</span>
        {next ? <span className="shrink-0 text-xs tabular-nums text-fg-muted">{next}</span> : null}
      </RouterLink>
    </li>
  );
}
