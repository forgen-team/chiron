import { errorMessage } from "@/src/shared/api/client";
import { cn } from "@/src/shared/lib/cn";

interface SaveErrorProps {
  /** 뮤테이션 오류(useMutation 의 error). 없으면(null) 아무것도 그리지 않는다. */
  error?: unknown;
  /** 화면이 만든 문구(입력 확인 등). error 보다 앞선다. */
  message?: string | null;
  /** 덧씌울 클래스(예: "mt-2", "sm:col-span-2"). */
  className?: string;
}

/** 저장·실행 실패 한 줄 — 버튼 근처 `<p role="alert">`. 불러오기 실패는 LoadError. */
export function SaveError({ error, message, className }: SaveErrorProps) {
  const text = message || (error ? errorMessage(error) : "");
  return text ? <p role="alert" className={cn("text-sm text-danger", className)}>{text}</p> : null;
}
