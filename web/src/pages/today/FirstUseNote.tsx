import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { Link } from "react-router-dom";
import { ackPrinciples, getPrinciplesAck, teamKeys } from "@/src/shared/api/team";
import { IconButton, useToast } from "@forgen-team/ui";
import { errorMessage } from "@/src/shared/api/client";
import { useT } from "@/src/shared/i18n";
import { touchLink } from "@/src/shared/ui/links";

/**
 * 첫 사용 카드 한 줄: 원칙을 확인하지 않았을 때만. × = 원칙 확인 저장 → 다시 안 나온다.
 * 원칙 전문은 설정 › 데이터.
 */
export function FirstUseNote() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const ack = useQuery({ queryKey: teamKeys.principles, queryFn: getPrinciplesAck });
  const close = useMutation({
    mutationFn: ackPrinciples,
    onSuccess: (at) => queryClient.setQueryData(teamKeys.principles, at),
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  if (ack.data !== null) { return null; }
  return (
    <div role="note" className="flex flex-wrap items-center gap-3 border border-accent bg-accent-subtle py-2 pl-4 pr-2 text-sm">
      <span className="min-w-[200px] flex-1 font-medium text-fg">{t("today.first_use")}</span>
      <Link to="/settings/data" className={touchLink}>{t("today.first_use_link")}</Link>
      <IconButton size="sm" variant="ghost" aria-label={t("today.first_use_close")} loading={close.isPending}
        icon={<X className="h-4 w-4" aria-hidden="true" />} onClick={() => close.mutate()} />
    </div>
  );
}
