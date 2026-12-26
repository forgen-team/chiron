import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { errorMessage } from "@/src/shared/api/client";
import { confirmReviewJoins, reviewKeys, type ReviewJoins } from "@/src/shared/api/review";
import { todayKeys } from "@/src/shared/api/signals";
import { teamKeys } from "@/src/shared/api/team";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { Button, useToast } from "@forgen-team/ui";

const SOURCE_LABEL: Record<ReviewJoins["sourceKind"], MessageKey> = {
  meeting: "review.source.meeting",
  slack: "review.source.slack",
  rehearsal: "review.source.practice",
};

/**
 * 성씨 붙임 확인을 기다리는 출처마다 한 칸. 자동 반영은 기다리지 않으므로 이미 넣은 근거 수도 함께 보이고,
 * 팀장이 직접 승인할 후보는 확인 뒤에 승인할 수 있다. 확인하면 목록을 다시 부른다.
 */
export function JoinsNotices({ joins }: { joins: ReviewJoins[] }) {
  if (joins.length === 0) { return null; }
  return (
    <div className="flex flex-col gap-2">
      {joins.map((j) => <JoinsNotice key={`${j.sourceKind}:${j.sourceId}`} joins={j} />)}
    </div>
  );
}

function JoinsNotice({ joins: j }: { joins: ReviewJoins }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const confirm = useMutation({
    mutationFn: () => confirmReviewJoins(j),
    onSuccess: async () => {
      toast.show(t("review.joins.done"));
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: reviewKeys.all }),
        queryClient.invalidateQueries({ queryKey: todayKeys.all }),
        queryClient.invalidateQueries({ queryKey: teamKeys.axes(j.memberId) }),
      ]);
    },
    onError: (error: unknown) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  return (
    <div role="note" className="flex flex-col gap-2 border border-line bg-warning-subtle p-3 text-sm text-fg">
      <p className="font-medium">{t("review.joins.title", { name: j.memberName, source: t(SOURCE_LABEL[j.sourceKind]) })}</p>
      <p className="text-fg-secondary">{t("review.joins.body")}</p>
      <p className="text-fg-secondary">{t("review.joins.counts", { auto: j.auto ?? 0, pending: j.pending })}</p>
      <ul className="list-inside list-disc">
        {j.joined.map((x) => <li key={x.text + x.token}>{t("meetings.joins_line", { text: x.text, name: x.display })}</li>)}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" loading={confirm.isPending} onClick={() => confirm.mutate()}>{t("meetings.joins_ok")}</Button>
        <Button asChild variant="ghost"><Link to="/settings/pseudonyms">{t("meetings.joins_split")}</Link></Button>
      </div>
    </div>
  );
}
