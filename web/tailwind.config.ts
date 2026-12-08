import type { Config } from "tailwindcss";
import { compat } from "@wooo-jin/tailwind-preset";

// 색·글자·간격은 @wooo-jin/tailwind-preset 의 이관용 compat preset(값은 @wooo-jin/tokens 의 CSS 변수).
const config: Config = {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  presets: [compat],
  plugins: [],
};

export default config;
