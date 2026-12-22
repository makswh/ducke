<script lang="ts">
  let {
    speedHistory = [] as number[],
    diskHistory = [] as number[],
    peakSpeedBytes = 0
  } = $props();

  const SAMPLE_COUNT = 90;
  const WIDTH = 800;
  const HEIGHT = 90;

  let maxVal = $derived(Math.max(peakSpeedBytes, 1024 * 1024));

  let bars = $derived.by(() => {
    const recent = speedHistory.slice(-SAMPLE_COUNT);
    const step = WIDTH / SAMPLE_COUNT;
    const barW = step * 0.5;
    return recent.map((val, idx) => {
      const barH = val > 0 ? Math.max(3, (val / maxVal) * (HEIGHT - 12)) : 0;
      return {
        x: (idx * step).toFixed(2),
        y: (HEIGHT - barH).toFixed(2),
        w: barW.toFixed(2),
        h: barH.toFixed(2)
      };
    });
  });

  let diskPath = $derived.by(() => {
    const recent = diskHistory.slice(-SAMPLE_COUNT);
    if (recent.length === 0) return '';
    const step = WIDTH / Math.max(1, SAMPLE_COUNT - 1);
    const halfBar = (WIDTH / SAMPLE_COUNT) * 0.25;
    return recent
      .map((val, idx) => {
        const x = (idx * step + halfBar).toFixed(2);
        const y = val > 0 ? (HEIGHT - (val / maxVal) * (HEIGHT - 14) - 6).toFixed(2) : (HEIGHT - 2).toFixed(2);
        return `${idx === 0 ? 'M' : 'L'} ${x} ${y}`;
      })
      .join(' ');
  });
</script>

<svg class="w-full h-[90px]" viewBox="0 0 {WIDTH} {HEIGHT}" preserveAspectRatio="none">
  {#each bars as bar}
    <rect x={bar.x} y={bar.y} width={bar.w} height={bar.h} fill="var(--color-accent)" opacity="0.85" />
  {/each}
  {#if diskPath}
    <path d={diskPath} fill="none" stroke="#22c55e" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
  {/if}
</svg>
