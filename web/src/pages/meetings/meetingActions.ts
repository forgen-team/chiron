import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  confirmJoins, decideCandidate, deleteMeeting, extractCandidates, meetingKeys, updateItem, updateMeeting,
  type Decision, type MeetingItem, type MeetingView, type Outcome,
} from "@/src/shared/api/meetings";
import { finishMeeting, talkKeys } from "@/src/shared/api/meetingTalk";
import { scenarioKeys } from "@/src/shared/api/scenarios";
import { todayKeys } from "@/src/shared/api/signals";
import { teamKeys } from "@/src/shared/api/team";
import { createEstimateReview } from "@/src/shared/api/work";

export type ItemPatch = { outcome?: Outcome | ""; answerNote?: string };

/** 진행에서 저장할 것(함께 보는 메모·면담한 날·추정 확인 답). */
export interface RecordDraft {
  heldAt: string;
  note: string;
  /** 일 종류 key → 팀원 답(비면 남기지 않음) */
  answers: Record<string, string>;
}

/** 추정 확인 답 하나(보여 준 배수와 함께 남긴다). */
export interface EstimateAnswer { typeKey: string; shownRatio: number; memberView: string }

/** 저장 한 번: 바뀐 메모·날짜(changed)와 추정 확인 답. planned 면 면담한 날은 보내지 않는다(마치기가 정한다). */
export interface SaveInput { draft: RecordDraft; planned: boolean; changed: boolean; answers: EstimateAnswer[] }

/** 한 면담 화면의 요청들. 결과(면담 view)는 그대로 query 캐시에 넣는다. */
export function useMeetingMutations(meetingId: string, memberId: string) {
  const queryClient = useQueryClient();
  const key = meetingKeys.one(meetingId);
  const put = (v: MeetingView) => queryClient.setQueryData(key, v);
  // 면담만(이야깃거리는 같은 키 아래 따로 — 마치기·닫기 때만 함께 다시 읽는다).
  const refresh = () => queryClient.invalidateQueries({ queryKey: key, exact: true });
  const refreshTalk = () => queryClient.invalidateQueries({ queryKey: talkKeys.one(meetingId) });
  const current = () => queryClient.getQueryData<MeetingView>(key);
  // 마치기·닫기는 면담 상태를 바꾼다 — 팀원·목록·오늘·준비(다음 1:1)도 새 값으로.
  const refreshAround = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: meetingKeys.list(memberId) }),
    queryClient.invalidateQueries({ queryKey: scenarioKeys.prep(memberId) }),
    queryClient.invalidateQueries({ queryKey: teamKeys.member(memberId) }),
    queryClient.invalidateQueries({ queryKey: teamKeys.members, exact: true }),
    queryClient.invalidateQueries({ queryKey: todayKeys.all }),
  ]);

  const item = useMutation({
    mutationFn: (v: { item: MeetingItem; patch: ItemPatch }) => updateItem(meetingId, v.item.scenarioId, v.patch),
    onMutate: (v) => {
      const view = current();
      if (!view || v.patch.outcome === undefined) { return; }
      const outcome = v.patch.outcome === "" ? null : v.patch.outcome;
      put({ ...view, items: view.items.map((it) => (it.scenarioId === v.item.scenarioId ? { ...it, outcome } : it)) });
    },
    onSettled: refresh,
  });

  async function saveRecord(v: SaveInput) {
    if (v.changed) {
      put(await updateMeeting(meetingId, { rawNote: v.draft.note, ...(v.planned ? {} : { heldAt: v.draft.heldAt }) }));
    }
    for (const a of v.answers) { await createEstimateReview(memberId, a); }
    if (v.answers.length > 0) { await queryClient.invalidateQueries({ queryKey: ["work"] }); }
  }

  /** 메모 저장(상태는 그대로). */
  const save = useMutation({ mutationFn: saveRecord });

  /** 1:1 마치기: 저장 → planned 를 held 로(체크 안 한 적은 줄은 서버가 다음 1:1 로 옮긴다). */
  const finish = useMutation({
    mutationFn: async (v: SaveInput & { heldAt: string }) => {
      await saveRecord(v);
      return finishMeeting(meetingId, { heldAt: v.heldAt });
    },
    onSuccess: async () => { await Promise.all([refresh(), refreshTalk(), refreshAround()]); },
  });

  /** 저장하고 마치기: 저장 → (아직 안 마쳤으면 마치기) → recorded 로 닫는다. */
  const close = useMutation({
    mutationFn: async (v: SaveInput & { heldAt: string }) => {
      await saveRecord(v);
      if (v.planned) { await finishMeeting(meetingId, { heldAt: v.heldAt }); }
      if (current()?.meeting.status !== "recorded") { put(await updateMeeting(meetingId, { status: "recorded" })); }
    },
    onSuccess: async () => { await Promise.all([refreshTalk(), refreshAround()]); },
  });

  const extract = useMutation({ mutationFn: () => extractCandidates(meetingId), onSuccess: put, onError: refresh });
  const joins = useMutation({ mutationFn: () => confirmJoins(meetingId), onSuccess: put });
  const decide = useMutation({
    mutationFn: (v: { candidateId: string; d: Decision }) => decideCandidate(meetingId, v.candidateId, v.d),
    onSuccess: async () => {
      await refresh();
      await queryClient.invalidateQueries({ queryKey: teamKeys.axes(memberId) });
      await markRecordedIfDone();
    },
  });

  /** 후보를 모두 확인하면 면담을 '기록 끝남(recorded)'으로(옛 "모두 검토 완료"). */
  async function markRecordedIfDone() {
    const view = current();
    if (!view || view.meeting.status !== "held" || view.candidates.length === 0) { return; }
    if (view.candidates.some((c) => c.state === "pending")) { return; }
    put(await updateMeeting(meetingId, { status: "recorded" }));
  }

  const remove = useMutation({
    mutationFn: () => deleteMeeting(meetingId),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: key });
      await refreshAround();
    },
  });
  return { item, save, finish, close, extract, joins, decide, remove, refresh };
}

export type MeetingMutations = ReturnType<typeof useMeetingMutations>;
