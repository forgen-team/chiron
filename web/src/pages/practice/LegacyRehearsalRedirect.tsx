import { useQuery } from "@tanstack/react-query";
import { Navigate, useLocation, useParams } from "react-router-dom";
import { getRehearsal, rehearsalKeys } from "@/src/shared/api/rehearsals";
import { Button, EmptyState } from "@forgen-team/ui";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { ApiError } from "@/src/shared/api/client";
import { useT } from "@/src/shared/i18n";

/** 옛 `?outcome=1`(결과 기록으로 스크롤) → `?step=5`, 나머지 검색값은 그대로. */
export function legacySearch(search: string): string {
  const params = new URLSearchParams(search);
  if (params.get("outcome") === "1") {
    params.delete("outcome");
    params.set("step", "5");
  }
  const query = params.toString();
  return query ? `?${query}` : "";
}

/** 옛 /practice/:rid → /members/:id/practice/:rid (연습의 팀원을 읽어 알아낸다). 없는 연습이면 없음 화면. */
export function LegacyRehearsalRedirect() {
  const { rid = "" } = useParams();
  const { search } = useLocation();
  const t = useT();
  const rehearsal = useQuery({ queryKey: rehearsalKeys.one(rid), queryFn: () => getRehearsal(rid) });
  if (rehearsal.isPending) {
    return <Page title={t("app.title.practice")} kind="read"><PageSkeleton /></Page>;
  }
  if (rehearsal.isError) {
    const gone = rehearsal.error instanceof ApiError && rehearsal.error.status === 404;
    return (
      <Page title={t("app.title.practice")} kind="read">
        {gone ? (
          <EmptyState title={t("practice.not_found")} description={t("practice.maybe_deleted")}
            action={<Button asChild variant="secondary"><RouterLink href="/members">{t("practice.go_members")}</RouterLink></Button>} />
        ) : (
          <LoadError error={rehearsal.error} onRetry={() => void rehearsal.refetch()} retrying={rehearsal.isFetching} />
        )}
      </Page>
    );
  }
  const { memberId, id } = rehearsal.data.rehearsal;
  return <Navigate replace to={`/members/${encodeURIComponent(memberId)}/practice/${encodeURIComponent(id)}${legacySearch(search)}`} />;
}
