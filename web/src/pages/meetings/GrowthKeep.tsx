import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Badge, Button, Section, useToast } from "@forgen-team/ui";
import { addGrowthNote, getGrowth, growthKeys } from "@/src/shared/api/growth";
import { errorMessage } from "@/src/shared/api/client";
import { useT } from "@/src/shared/i18n";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { noteLines } from "./talkLines";

/**
 * 1:1 후속의 '성장 기록에 남기기'(시안 v5 follow: 함께 보는 메모 한 줄 → 어디에 남길지 '성장 기록' → 남기기).
 * 근거 후보(ReviewStep)는 서버가 뽑은 성향 근거라 그대로 두고, 메모 줄을 팀원의 성장 기록 '해낸 것'으로 남긴다.
 * 이미 같은 글로 남긴 줄은 '남김 → 성장 기록'으로 보인다. 메모가 비면 그리지 않는다.
 */
export function GrowthKeep({ memberId, sharedNote }: { memberId: string; sharedNote: string }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const lines = noteLines(sharedNote);
  const growth = useQuery({ queryKey: growthKeys.member(memberId), queryFn: () => getGrowth(memberId), enabled: lines.length > 0 });
  const keep = useMutation({
    mutationFn: (text: string) => addGrowthNote(memberId, { kind: "did", text }),
    onSuccess: (g) => { queryClient.setQueryData(growthKeys.member(memberId), g); toast.show(t("meetings.oo.growth_toast")); },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  if (lines.length === 0) { return null; }
  const kept = new Set((growth.data?.items ?? []).filter((it) => it.origin === "note").map((it) => it.text));
  return (
    <Section title={t("meetings.oo.growth")} description={t("meetings.oo.growth_hint")}>
      <ul aria-label={t("meetings.oo.growth")} className="divide-y divide-line">
        {lines.map((line, i) => (
          <li key={`${i}-${line}`} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2 text-sm">
            <span className="shrink-0"><SourceMark kind="m" /></span>
            <span className="min-w-0 flex-1 break-words text-fg">“{line}”</span>
            {kept.has(line) ? <Badge tone="positive">{t("meetings.oo.growth_kept")}</Badge> : (
              <Button size="sm" variant="secondary" disabled={keep.isPending || growth.isPending}
                aria-label={t("meetings.oo.growth_keep_label", { text: line })} onClick={() => keep.mutate(line)}>
                {t("meetings.oo.growth_keep")}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Section>
  );
}
