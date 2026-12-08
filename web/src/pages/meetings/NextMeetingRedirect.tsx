import { useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Navigate, useParams, useSearchParams } from "react-router-dom";
import { getPrep, reselectPrep, scenarioKeys, type PrepResult } from "@/src/shared/api/scenarios";
import { getMember, teamKeys } from "@/src/shared/api/team";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { useT } from "@/src/shared/i18n";

/** 질문이 하나라도 있는 준비인가(날짜만 넣어 만든 준비는 아직 고르지 않은 것). */
function hasItems(res: PrepResult | undefined): boolean {
  return Boolean(res?.prep && res.prep.questions.length + res.prep.observations.length > 0);
}

/**
 * /members/:id/meetings/next — 다음 면담(그 팀원의 준비 중인 면담)을 준비 단계로 연다.
 * 준비가 있으면 그 면담, 없으면(또는 질문이 비었으면) 처음 고르기로 만든 면담으로 replace. ?signal= 은 고르기에 넘기고 그대로 들고 간다.
 * 처음 고르기로 생긴 면담은 날짜·내 항목·답을 넣기 전까지 오늘·돌아보기의 "기록 안 한 면담"에 잡히지 않는다(서버 untouchedPlannedSQL).
 * 함께 일하지 않게 된 팀원이면 팀원 화면으로.
 */
export function NextMeetingRedirect() {
  const t = useT();
  const { id = "" } = useParams();
  const [params] = useSearchParams();
  const signal = params.get("signal") ?? "";
  const queryClient = useQueryClient();
  const member = useQuery({ queryKey: teamKeys.member(id), queryFn: () => getMember(id) });
  const active = member.data !== undefined && member.data.archivedAt === null;
  const prep = useQuery({ queryKey: scenarioKeys.prep(id), queryFn: () => getPrep(id), enabled: active });
  const select = useMutation({
    mutationFn: () => reselectPrep(id, signal),
    onSuccess: (res) => queryClient.setQueryData(scenarioKeys.prep(id), res),
  });
  const started = useRef(false);
  const needsSelect = prep.data !== undefined && !hasItems(prep.data);
  useEffect(() => {
    if (needsSelect && !started.current) {
      started.current = true;
      select.mutate();
    }
  }, [needsSelect, select]);

  const enc = encodeURIComponent(id);
  if (member.data?.archivedAt) { return <Navigate to={`/members/${enc}`} replace />; }
  const target = hasItems(prep.data) ? prep.data!.prep!.meetingId : select.data?.prep?.meetingId;
  if (target) {
    const query = new URLSearchParams({ step: "prep" });
    if (signal) { query.set("signal", signal); }
    return <Navigate to={`/members/${enc}/meetings/${encodeURIComponent(target)}?${query.toString()}`} replace />;
  }
  const title = member.data ? t("app.title.meeting_of", { name: member.data.displayName }) : t("app.title.meeting");
  const error = member.error ?? prep.error ?? select.error;
  if (error) {
    const retry = () => {
      if (member.isError) { void member.refetch(); }
      if (prep.isError) { void prep.refetch(); }
      if (select.isError) { select.reset(); started.current = false; void prep.refetch(); }
    };
    return (
      <Page title={title} kind="read">
        <LoadError what={t("meetings.next_what")} error={error} notFound={t("meetings.member_not_found")} onRetry={retry} />
      </Page>
    );
  }
  return (
    <Page title={title}>
      <PageSkeleton label={t("meetings.preparing")} />
    </Page>
  );
}
