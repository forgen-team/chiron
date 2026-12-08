import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}

/** 키보드 포커스 고리(마우스 클릭에는 안 보임). */
export const focusRing = "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus";
