/// <reference types="svelte" />
/// <reference types="vite/client" />

declare const __APP_VERSION__: string;

declare module 'lottie-web/build/player/lottie_light' {
  import type { LottiePlayer } from 'lottie-web';
  const lottieLight: LottiePlayer;
  export default lottieLight;
}
