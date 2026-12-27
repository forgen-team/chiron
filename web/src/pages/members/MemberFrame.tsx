import { Link } from "react-router-dom";
import { LinkTabs } from "@forgen-team/ui";
import { enteredFrom } from "@/src/app/sections";
import type { ScrollState } from "@/src/app/scrollMemory";
import { useT, type MessageKey } from "@/src/shared/i18n";

/**
 * 팀원 페이지 틀(v5 2단 — 구역 → 팀원): 위 줄('← 들어온 구역' + 경로)과 탭.
 * 팀원 화면(/members/:id?tab=)과 1:1 화면(/members/:id/meetings/:mid?step=)이 같은 틀을 쓴다 — 1:1 은 팀원 맥락 안의 한 탭이다.
 * 탭·단계 이동은 기록을 쌓는다(push): 브라우저 뒤로가 단계 → 탭 → 구역 순서로 돌아간다.
 * 탭 이름은 v5 시안 그대로(사람·1:1·활동·약속·성장 기록).
 */

export type MemberTab = "person" | "oo" | "activity" | "promises" | "growth";

export const MEMBER_TABS: readonly { key: MemberTab; label: MessageKey }[] = [
  { key: "person", label: "members.tab.person" },
  { key: "oo", label: "members.tab.oo" },
  { key: "activity", label: "members.tab.activity" },
  { key: "promises", label: "members.tab.promises" },
  { key: "growth", label: "members.tab.growth" },
];

/** 팀원 화면(/members/:id)이 그리는 것: 사람 · 1:1 기록(지난 1:1·연습 — 1:1 탭 아래) · 활동 · 약속 · 성장 기록. */
export type MemberView = "person" | "history" | "activity" | "promises" | "growth";

/** 주소의 ?tab= → 보기. 옛 값: 알기 know·상태 state → 사람, 대화 talk → 1:1 기록, 일 work → 활동. (?tab=oo 는 화면이 1:1 탭 주소로 옮긴다 — tabRedirect) */
export function memberViewOf(value: string | null): MemberView {
  if (value === "talk" || value === "history") { return "history"; }
  if (value === "activity" || value === "work") { return "activity"; }
  if (value === "promises") { return "promises"; }
  if (value === "growth") { return "growth"; }
  return "person";
}

/** 보기가 속한 탭(1:1 기록은 1:1 탭). */
export function tabOfView(view: MemberView): MemberTab {
  return view === "history" ? "oo" : view;
}

/** 탭 주소. 1:1 은 그 팀원의 지금 1:1(다음 면담, 준비 중이면 그 면담)로 연다. */
export function memberTabHref(memberId: string, tab: MemberTab): string {
  const base = `/members/${encodeURIComponent(memberId)}`;
  if (tab === "person") { return base; }
  if (tab === "oo") { return `${base}/meetings/next`; }
  return `${base}?tab=${tab}`;
}

/**
 * 주소의 탭 키가 팀원 화면이 아닌 탭을 가리키면 그 탭 주소(replace 로 옮긴다), 아니면 null.
 * 탭 키는 MEMBER_TABS 의 key 그대로다 — 1:1 탭(oo)은 팀원 화면의 보기가 아니라 지금 1:1 화면이라 ?tab=oo 로 열면 그리로 간다.
 */
export function tabRedirect(memberId: string, value: string | null): string | null {
  return value === "oo" ? memberTabHref(memberId, "oo") : null;
}

/** 1:1 기록(지난 1:1·연습) 주소 — 옛 대화 탭 주소를 그대로 쓴다. */
export function oneOnOneHistoryHref(memberId: string): string {
  return `/members/${encodeURIComponent(memberId)}?tab=talk`;
}

const RESTORE: ScrollState = { restoreScroll: true };

/**
 * 위 줄: 경로 '구역 › 이름 › 탭(› 단계)'(구역과 탭 이름이 같으면 탭 칸 생략). 스크롤해도 위에 붙어 있다.
 * 첫 칸(구역)이 곧 돌아가는 링크다(들어온 구역의 보던 주소·스크롤로, 이름 'Back to 구역') — 따로 '← 구역'을 두면
 * "← This week | This week › …"처럼 구역 이름이 두 번 나와서 뺐다(oss-r7 README 검수, Y5 '한 번만'과 같은 원칙).
 * Witems 셸은 자기 ← 를 그리고, 지금 어디인지(경로)는 두 모드 모두 이 줄이 보여 준다.
 */
export function PathBar({ name, tab, step }: { name: string; tab: MemberTab; step?: string | null }) {
  const t = useT();
  const from = enteredFrom();
  const tabLabel = t(MEMBER_TABS.find((x) => x.key === tab)!.label);
  // 들어온 구역과 탭 이름이 같으면(1:1 구역 → 1:1 탭) 탭 칸은 빼고 한 번만 보인다 — "1:1 › 이름 › 1:1 › 준비" 반복 방지(oss-r6 Y5).
  const showTab = tabLabel !== from.label;
  return (
    <div className="sticky top-0 z-10 -mx-2 flex min-w-0 items-center border-b border-line bg-canvas px-2 py-2 text-sm print:hidden">
      <nav aria-label={t("app.nav.where")} className="min-w-0 truncate text-fg-secondary">
        <ol className="flex min-w-0 items-center gap-2">
          <li className="shrink-0">
            <Link to={from.href} state={RESTORE} aria-label={t("app.nav.entered", { section: from.label })}
              className="hover:text-fg hover:underline">{from.label}</Link>
          </li>
          <li aria-hidden="true">›</li>
          <li className="truncate font-medium text-fg" aria-current={!showTab && !step ? "page" : undefined}>{name}</li>
          {showTab ? <><li aria-hidden="true">›</li><li aria-current={step ? undefined : "page"}>{tabLabel}</li></> : null}
          {step ? <><li aria-hidden="true">›</li><li aria-current="page">{step}</li></> : null}
        </ol>
      </nav>
    </div>
  );
}

/** 팀원 탭 — 진짜 링크(⌘·가운데 클릭은 새 탭), 그냥 클릭도 기록을 쌓는다. */
export function MemberTabs({ memberId, active }: { memberId: string; active: MemberTab }) {
  const t = useT();
  const items = MEMBER_TABS.map((tab) => ({ value: tab.key, label: t(tab.label), href: memberTabHref(memberId, tab.key) }));
  return <LinkTabs label={t("members.tabs")} value={active} items={items} />;
}
