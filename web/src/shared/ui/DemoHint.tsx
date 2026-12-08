import { useQuery } from "@tanstack/react-query";
import { getStatus } from "@/src/shared/api/client";
import { isWitems } from "@/src/shared/config/runtime";
import { useT } from "@/src/shared/i18n";

/**
 * 팀원이 하나도 없는 빈 상태에서 예시 팀으로 둘러보는 길 한 줄. 예시 팀은 이 서버에 섞지 않고
 * 따로 켠다(`chiron --demo` — 임시 데이터 폴더). 단독판에서, 예시 모드가 아닐 때만 보인다.
 */
export function DemoHint() {
  const { data } = useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000 });
  const t = useT();
  if (isWitems() || !data || data.demo) { return null; }
  const [before, after] = t("common.demo_hint").split("{command}");
  return (
    <span>{before}<code>chiron --demo</code>{after}</span>
  );
}
