import type HlsType from 'hls.js';

let hlsPromise: Promise<typeof HlsType> | null = null;

/**
 * Lazily loads `hls.js` on demand so Desktop startup avoids parsing ~594 KB
 * until an HLS stream (.m3u8) is actually requested.
 */
export function loadHls(): Promise<typeof HlsType> {
  if (!hlsPromise) {
    hlsPromise = import('hls.js').then((m) => m.default);
  }
  return hlsPromise;
}
