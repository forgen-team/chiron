import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ackPrinciples, getPrinciplesAck, teamKeys } from "@/src/shared/api/team";
import { Button, Section } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { PRINCIPLES } from "../members/labels";

/** 설정 › 데이터 맨 위 "원칙" 4줄(화면 글자 그대로). 사전 키 — 그릴 때 t(). */
export const PRINCIPLE_KEYS: readonly MessageKey[] = [
  "settings.principles.no_rank",
  "settings.principles.approved_only",
  "settings.principles.pseudonyms_first",
  "settings.principles.nothing_to_members",
];

/** 원칙 문구 본문 — 화면에 그대로. boxed=false 면 옅은 면 없이(Section 안 등 이미 구획이 있는 곳). */
export function PrinciplesText({ boxed = true }: { boxed?: boolean }) {
  return (
    <div className={boxed ? "bg-canvas-muted p-3 text-sm text-fg-secondary" : "text-sm text-fg-secondary"}>
      <p className="text-fg">{PRINCIPLES.lead}</p>
      <ul className="mt-1 list-disc space-y-1 pl-4">
        {PRINCIPLES.items.map((line) => <li key={line}>{line}</li>)}
      </ul>
    </div>
  );
}

/** 원칙을 확인한 때(null = 첫 실행, 아직 확인 안 함). 불러오기 전·실패는 undefined. */
export function usePrinciplesAck() {
  return useQuery({ queryKey: teamKeys.principles, queryFn: getPrinciplesAck });
}

function useAck() {
  const queryClient = useQueryClient();
  return useMutation({ mutationFn: ackPrinciples, onSuccess: (at) => queryClient.setQueryData(teamKeys.principles, at) });
}

/** 첫 실행에 한 번 보이는 원칙 확인(R5). 확인하면 settings 에 시각이 남고 다시 보이지 않는다(설정 › 데이터 "원칙"에서 다시 보기). */
export function FirstRunPrinciples() {
  const ack = usePrinciplesAck();
  const confirm = useAck();
  const t = useT();
  if (ack.data !== null) { return null; }
  return (
    <Section variant="card" title={t("settings.principles.first_title")}>
      <div className="flex flex-col gap-3">
        <PrinciplesText boxed={false} />
        <SaveError error={confirm.error} />
        <Button variant="primary" className="self-start" loading={confirm.isPending} onClick={() => confirm.mutate()}>{t("settings.principles.confirm")}</Button>
      </div>
    </Section>
  );
}
