import type { MouseEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import { usePageActionHandlers } from "@/src/app/pageActionsContext";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { errorMessage } from "@/src/shared/api/client";
import { cxKeys, getCXStatus, listCXFeatures, listCXFeedback, suggestCX } from "@/src/shared/api/cx";
import { findingsOf } from "@/src/shared/api/meetings";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { Button, EmptyState, LinkTabs, ListSkeleton, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { FeatureBoard } from "./FeatureBoard";
import { FeedbackQueue } from "./FeedbackQueue";

export const FEEDBACK_PATH = "/work/feedback";

const TABS: readonly { key: "features" | "pending" | "done"; label: MessageKey }[] = [
  { key: "features", label: "feedback.tab.features" },
  { key: "pending", label: "feedback.tab.pending" },
  { key: "done", label: "feedback.tab.done" },
];
type TabKey = (typeof TABS)[number]["key"];

/**
 * 기능 피드백(배분 섹션 아래 화면 `/work/feedback`): 출시한 기능마다 CX 채널 피드백 수·종류·달별 추이,
 * AI 가 낸 피드백 ↔ 기능 후보의 확정(대기·확인한 것). 주소: ?tab=features|pending|done · ?item=(기능).
 */
export function FeedbackPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const t = useT();
  const tab: TabKey = TABS.find((x) => x.key === params.get("tab"))?.key ?? "features";
  const item = params.get("item");
  const status = useQuery({ queryKey: cxKeys.status, queryFn: getCXStatus });
  const suggest = useSuggest();
  const enabled = status.data?.settings.enabled === true;
  usePageActionHandlers({ "cx-suggest": enabled ? () => suggest.mutate() : null });

  const hrefWith = (patch: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    Object.entries(patch).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    const q = next.toString();
    return q ? `${FEEDBACK_PATH}?${q}` : FEEDBACK_PATH;
  };

  return (
    <Page title={t("app.title.feedback")} kind={SECTION_KIND}>
      {status.isPending ? <div aria-busy="true" aria-label={t("app.title.feedback")}><ListSkeleton rows={4} /></div> : null}
      {status.isError ? <LoadError what={t("feedback.settings_what")} error={status.error} onRetry={() => void status.refetch()} /> : null}
      {status.data && !enabled ? (
        <EmptyState title={t("feedback.off")}
          action={<Button asChild variant="secondary"><RouterLink href="/settings/cx">{t("feedback.settings")}</RouterLink></Button>} />
      ) : null}
      {enabled ? (
        <>
          {suggest.held ? <HoldNotice held={suggest.held.held} findings={suggest.held.findings} busy={suggest.isPending} onRetry={() => suggest.mutate()} /> : null}
          <Tabs tab={tab} hrefOf={(k) => hrefWith({ tab: k === "features" ? null : k, item: null })} pending={status.data?.status.pending} />
          <Body tab={tab} item={item} hrefOf={(id) => hrefWith({ item: id })} onClose={() => navigate(hrefWith({ item: null }), { replace: true })} />
        </>
      ) : null}
    </Page>
  );
}

/** AI 후보 뽑기: 후보 없는 오래된 글부터 한 번에 20건(가명 처리 → AI). 보류면 이름 등록 안내. */
function useSuggest() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const m = useMutation({
    mutationFn: suggestCX,
    onSuccess: async (r) => {
      await queryClient.invalidateQueries({ queryKey: cxKeys.all });
      toast.show(r.sent === 0 ? t("feedback.suggest_none") : `${t("feedback.suggest_done", { sent: r.sent, linked: r.linked })}${r.remaining > 0 ? t("feedback.suggest_left", { remaining: r.remaining }) : ""}`);
    },
    onError: (error) => { if (!findingsOf(error)) { toast.show(errorMessage(error), { tone: "danger" }); } },
  });
  const findings = m.isError ? findingsOf(m.error) : null;
  const held = findings ? { held: (m.error as { code?: string }).code === "PSEUDONYM_HOLD", findings } : null;
  return { mutate: () => m.mutate(), isPending: m.isPending, held };
}

/** 탭은 링크(새 탭 가능), 그냥 클릭은 replace(탭 전환은 기록을 쌓지 않는다). */
function Tabs({ tab, hrefOf, pending }: { tab: TabKey; hrefOf: (k: TabKey) => string; pending?: number }) {
  const navigate = useNavigate();
  const t = useT();
  const items = TABS.map((x) => ({ value: x.key, label: t(x.label), href: hrefOf(x.key), count: x.key === "pending" ? pending : undefined }));
  const replace = (e: MouseEvent<HTMLDivElement>) => {
    const anchor = (e.target as HTMLElement).closest("a");
    if (!anchor || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) { return; }
    const index = [...e.currentTarget.querySelectorAll("a")].indexOf(anchor);
    if (index < 0 || !items[index]) { return; }
    e.preventDefault();
    navigate(items[index].href, { replace: true });
  };
  return <div onClickCapture={replace}><LinkTabs label={t("feedback.tabs")} value={tab} items={items} /></div>;
}

function Body({ tab, item, hrefOf, onClose }: { tab: TabKey; item: string | null; hrefOf: (id: string) => string; onClose: () => void }) {
  const t = useT();
  const features = useQuery({ queryKey: cxKeys.features, queryFn: listCXFeatures });
  const state = tab === "done" ? "decided" : "pending";
  const feedback = useQuery({ queryKey: cxKeys.feedback(state), queryFn: () => listCXFeedback(state), enabled: tab !== "features" });
  const loading = features.isPending || (tab !== "features" && feedback.isPending);
  if (loading) { return <div aria-busy="true" aria-label={t("app.title.feedback")}><ListSkeleton rows={4} /></div>; }
  if (features.isError) { return <LoadError what={t("feedback.features_what")} error={features.error} onRetry={() => void features.refetch()} />; }
  if (tab === "features") { return <FeatureBoard features={features.data} item={item} hrefOf={hrefOf} onClose={onClose} />; }
  if (feedback.isError) { return <LoadError what={t("feedback.feedback_what")} error={feedback.error} onRetry={() => void feedback.refetch()} />; }
  const list = feedback.data ?? [];
  if (list.length === 0) {
    return <EmptyState title={tab === "pending" ? t("feedback.pending_empty") : t("feedback.done_empty")} />;
  }
  return <FeedbackQueue key={tab} items={list} features={features.data} />;
}
