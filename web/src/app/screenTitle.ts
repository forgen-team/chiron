import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { getRehearsal, rehearsalKeys } from "@/src/shared/api/rehearsals";
import { getMember, teamKeys } from "@/src/shared/api/team";
import { useLang } from "@/src/shared/i18n";
import { memberIdIn, rehearsalIdFrom } from "./pageActions";
import { useRegisteredTitleParts } from "./pageActionsContext";
import { titleFor } from "./titles";

/**
 * 지금 화면 제목(셸 setTitle·단독판 h1 같은 값). 팀원 이름·연습 상황은 화면과 같은 query 캐시를 읽고,
 * 면담 날짜·조치 요약 같은 나머지 조각은 화면이 usePageTitleParts 로 넘긴다.
 */
export function useScreenTitle(): string | null {
  const { pathname } = useLocation();
  const memberId = memberIdIn(pathname);
  const member = useQuery({ queryKey: teamKeys.member(memberId ?? ""), queryFn: () => getMember(memberId ?? ""), enabled: memberId !== null });
  const rehearsalId = rehearsalIdFrom(pathname);
  const rehearsal = useQuery({ queryKey: rehearsalKeys.one(rehearsalId ?? ""), queryFn: () => getRehearsal(rehearsalId ?? ""), enabled: rehearsalId !== null });
  const parts = useRegisteredTitleParts();
  const lang = useLang();
  return titleFor(pathname, {
    memberName: memberId ? member.data?.displayName : null,
    situation: rehearsalId ? rehearsal.data?.rehearsal.situation : null,
    ...parts,
  }, lang);
}
