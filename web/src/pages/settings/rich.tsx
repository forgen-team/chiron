import { Fragment, type ReactNode } from "react";

/** 사전 문구의 {name} 자리에 React 노드(<code> 등)를 넣는다. 문구 순서는 언어마다 달라도 된다. */
export function rich(text: string, nodes: Record<string, ReactNode>): ReactNode {
  return text.split(/\{(\w+)\}/g).map((part, i) => <Fragment key={i}>{i % 2 === 1 ? (nodes[part] ?? `{${part}}`) : part}</Fragment>);
}
