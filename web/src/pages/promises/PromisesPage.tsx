import { useQuery } from "@tanstack/react-query";
import { EmptyState, ListSkeleton } from "@forgen-team/ui";
import { listPromises, promiseKeys } from "@/src/shared/api/promises";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { PromiseGroups } from "../members/Promises";

/**
 * 약속 구역(v5 ⑥): 함께 일하는 팀원의 약속을 상태별로(완료 후보 · 기한 지남 · 진행 중 · 끝남).
 * 사람 이름 → 그 팀원 페이지의 약속 탭. 확정·아직·완료·다음 1:1 로는 제자리에서.
 */
export function PromisesPage() {
  const t = useT();
  const promises = useQuery({ queryKey: promiseKeys.all, queryFn: listPromises });
  return (
    <Page title={t("app.nav.promises")} kind={SECTION_KIND}>
      <p className="mb-6 text-sm text-fg-secondary">{t("app.promises.sub")}</p>
      {promises.isPending ? <ListSkeleton /> : promises.isError ? <LoadError error={promises.error} onRetry={() => void promises.refetch()} /> : (
        promises.data.length === 0
          ? <EmptyState title={t("app.promises.empty")} description={t("app.promises.empty_hint")} />
          : <PromiseGroups promises={promises.data} showWho />
      )}
    </Page>
  );
}
