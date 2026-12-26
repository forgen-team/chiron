import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App";
// 글꼴: IBM Plex Sans KR·Mono(forgen 정체성) — 빌드에 함께 묶음, 외부 요청 없음. Witems 안에서는 셸이 싣는다.
import "@fontsource/ibm-plex-sans-kr/400.css";
import "@fontsource/ibm-plex-sans-kr/500.css";
import "@fontsource/ibm-plex-sans-kr/600.css";
import "@fontsource/ibm-plex-mono/400.css";
import "./styles/globals.css";

const root = document.getElementById("root");
if (!root) { throw new Error("#root not found"); }

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
