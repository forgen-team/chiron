import { useQuery } from "@tanstack/react-query";
import { isWitems } from "@/src/shared/config/runtime";
import { getStatus } from "./client";

/**
 * 예시 팀(chiron --demo)으로 떠 있는지(GET /v1/status 의 demo). Witems 는 예시 팀이 없어 묻지 않는다.
 * 예시 팀에서는 서버 DemoGuard(internal/http/handlers/demo.go)가 /v1/collect/* 전부와 /v1/slack·/v1/cx 쓰기를 막는다 —
 * 그 주소를 부르는 버튼은 눌러도 '예시 팀은 가져오지 않아요' 오류만 나므로 화면에서 숨긴다(r7 demo-buttons).
 */
export function useDemo(): boolean {
  return useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000, enabled: !isWitems() }).data?.demo === true;
}
