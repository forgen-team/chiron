import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  addTopic, getTalk, setAgendaCheck, setPrivateNote, setTopicRemoved, talkKeys, topicCheckKey,
  type MeetingTalk, type Topic, type TopicSection,
} from "@/src/shared/api/meetingTalk";

/** 이 1:1 의 이야깃거리·안건 체크·나만 보는 메모·그 사이 활동(planned 면 서버가 읽을 때 채운다). */
export function useTalk(meetingId: string) {
  return useQuery({ queryKey: talkKeys.one(meetingId), queryFn: () => getTalk(meetingId) });
}

/**
 * 이야깃거리 요청들. 빼기·되돌리기·체크는 화면을 먼저 바꾸고(낙관적), 실패하면 다시 읽어 되돌린다.
 */
export function useTalkMutations(meetingId: string) {
  const queryClient = useQueryClient();
  const key = talkKeys.one(meetingId);
  const edit = (fn: (talk: MeetingTalk) => MeetingTalk) => {
    const talk = queryClient.getQueryData<MeetingTalk>(key);
    if (talk) { queryClient.setQueryData(key, fn(talk)); }
  };
  const refresh = () => queryClient.invalidateQueries({ queryKey: key });

  const add = useMutation({
    mutationFn: (v: { section: TopicSection; text: string }) => addTopic(meetingId, v.section, v.text),
    onSuccess: (topic) => edit((talk) => ({ ...talk, topics: [...talk.topics, topic] })),
  });

  /** 빼기(removed)·되돌리기. 적은 줄은 빼면 서버가 지우므로 목록에서도 없앤다. 체크도 함께 풀린다. */
  const remove = useMutation({
    mutationFn: (v: { topic: Topic; removed: boolean }) => setTopicRemoved(meetingId, v.topic.id, v.removed),
    onMutate: (v) => edit((talk) => ({
      ...talk,
      topics: v.removed && v.topic.kind === "note"
        ? talk.topics.filter((x) => x.id !== v.topic.id)
        : talk.topics.map((x) => (x.id === v.topic.id ? { ...x, removed: v.removed } : x)),
      checks: talk.checks.filter((c) => c !== topicCheckKey(v.topic.id)),
    })),
    onError: refresh,
  });

  const check = useMutation({
    mutationFn: (v: { key: string; checked: boolean }) => setAgendaCheck(meetingId, v.key, v.checked),
    onMutate: (v) => edit((talk) => ({
      ...talk, checks: v.checked ? [...talk.checks.filter((c) => c !== v.key), v.key] : talk.checks.filter((c) => c !== v.key),
    })),
    onError: refresh,
  });

  const privateNote = useMutation({
    mutationFn: (note: string) => setPrivateNote(meetingId, note),
    onSuccess: (_, note) => edit((talk) => ({ ...talk, privateNote: note.trim() ? note : null })),
  });

  return { add, remove, check, privateNote };
}

export type TalkMutations = ReturnType<typeof useTalkMutations>;
