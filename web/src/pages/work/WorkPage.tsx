import type { MouseEvent } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { isAllocatable, listMembers, teamKeys, type Member } from "@/src/shared/api/team";
import { Button, EmptyState, LinkTabs } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { CheckTab } from "./CheckTab";
import { ItemsTab } from "./ItemsTab";
import { WorkOverlays } from "./ItemSheets";
import { PlanTab } from "./PlanTab";
import { Loading, useScreenParams } from "./shared";
import { TimeTab } from "./TimeTab";

const TABS: ReadonlyArray<{ key: "plan" | "items" | "time" | "check"; label: MessageKey }> = [
  { key: "plan", label: "work.tab.plan" },
  { key: "items", label: "work.tab.items" },
  { key: "time", label: "work.tab.time" },
  { key: "check", label: "work.tab.check" },
];

type TabKey = (typeof TABS)[number]["key"];

function tabOf(value: string | null): TabKey {
  return TABS.find((t) => t.key === value)?.key ?? "plan";
}

/** 탭마다 주소가 있어(`?tab=`) 진짜 링크로 그린다 — ⌘·가운데 클릭은 새 탭. 그냥 클릭은 기록을 쌓지 않게 replace 로 바꾼다. */
function Tabs({ active }: { active: TabKey }) {
  const navigate = useNavigate();
  const t = useT();
  const hrefOf = (key: TabKey) => `/work?tab=${key}`;
  const onClickCapture = (e: MouseEvent<HTMLDivElement>) => {
    const anchor = (e.target as HTMLElement).closest("a");
    if (!anchor || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) { return; }
    const links = Array.from(e.currentTarget.querySelectorAll("a"));
    const tab = TABS[links.indexOf(anchor)];
    if (!tab) { return; }
    e.preventDefault();
    navigate(hrefOf(tab.key), { replace: true });
  };
  return (
    <div onClickCapture={onClickCapture}>
      <LinkTabs label={t("work.tabs")} value={active} items={TABS.map((tab) => ({ value: tab.key, label: t(tab.label), href: hrefOf(tab.key) }))} />
    </div>
  );
}

/** 배분(`/work`) — 탭: 계획 · 일 · 가용 시간 · 점검. 일 기록 시트·끝남 기록 시트·일 옆 패널은 어느 탭에서나 주소로 열린다. */
export function WorkPage() {
  const { params } = useScreenParams();
  const tab = tabOf(params.get("tab"));
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const t = useT();
  return (
    <Page title={t("app.nav.work")} kind={SECTION_KIND}>
      <Tabs active={tab} />
      <Body tab={tab} members={members} />
    </Page>
  );
}

function Body({ tab, members }: { tab: TabKey; members: UseQueryResult<Member[]> }) {
  const t = useT();
  if (members.isPending) { return <Loading />; }
  if (members.isError) { return <LoadError compact what={t("work.members_what")} error={members.error} onRetry={() => void members.refetch()} />; }
  // 배분은 개발 직군만(직군): 후보·일 기록 담당·가용 시간 모두 함께 일하는 개발 직군 팀원 기준.
  const all = members.data;
  const dev = all.filter((m) => !m.archivedAt && isAllocatable(m));
  if (dev.length === 0) {
    return (
      // 개발 직군 팀원이 없을 때(직군 미정 포함) — 배분 화면 전체의 빈 상태.
      <EmptyState title={t("work.no_dev")} description={noDevReason(all, t)}
        action={<Button asChild variant="secondary"><RouterLink href="/members">{t("work.to_members")}</RouterLink></Button>} />
    );
  }
  return (
    <>
      {tab === "plan" ? <PlanTab members={dev} /> : null}
      {tab === "items" ? <ItemsTab members={all} /> : null}
      {tab === "time" ? <TimeTab /> : null}
      {tab === "check" ? <CheckTab members={dev} /> : null}
      <WorkOverlays members={dev} />
    </>
  );
}

/** 개발 직군 팀원이 없을 때의 이유 한 줄: 배분은 직군이 '개발'인 팀원만 — 직군이 빈 팀원이 있으면 그 수도(역할 글만 적은 경우). */
function noDevReason(all: Member[], t: ReturnType<typeof useT>): string {
  const unset = all.filter((m) => !m.archivedAt && !m.jobFamily).length;
  const why = t("work.no_dev_why");
  return unset ? `${why} ${t("work.no_dev_unset", { count: unset })}` : why;
}
