import { useQuery } from "@tanstack/react-query";
import type { Meeting } from "@/src/shared/api/meetings";
import { getMemberState, stateKeys } from "@/src/shared/api/state";
import { List, ListRow, Section } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { StateCheckForm } from "./StateCheckForm";
import { checkLine } from "./labels";

/**
 * 면담 ② 기록 단계 오른쪽의 상태 체크 칸. 면담한 날·면담 id 로 남고,
 * 이 면담에서 남긴 체크는 아래에 보인다(고치기·제외는 팀원 화면 상태 탭의 체크 기록에서).
 * 기록 단계의 주 버튼(기록 저장하고 후보 뽑기)은 따로 있으므로 저장은 보조 버튼.
 */
export function MeetingStateCheck({ meeting }: { meeting: Meeting }) {
  const t = useT();
  const state = useQuery({ queryKey: stateKeys.member(meeting.memberId), queryFn: () => getMemberState(meeting.memberId) });
  const mine = (state.data?.checks ?? []).filter((c) => c.sourceKind === "meeting" && c.sourceId === meeting.id && !c.excludedAt);
  return (
    <section aria-label={t("state.meeting_check")} className="flex flex-col gap-4">
      <StateCheckForm memberId={meeting.memberId} sourceKind="meeting" sourceId={meeting.id} defaultDate={meeting.heldAt?.slice(0, 10)}
        heading={t("app.record.state")} primary={false} />
      {mine.length > 0 ? (
        <Section headingLevel={3} title={t("state.meeting_checks")}>
          <List>{mine.map((c) => <ListRow key={c.id} title={checkLine(c)} />)}</List>
        </Section>
      ) : null}
    </section>
  );
}
