import fs from 'node:fs';
import path from 'node:path';

const outputPath = process.env.DUCKE_OUTPUT_PATH || 'demo.json';
const mode = process.env.DUCKE_MODE || 'update';
const cfg = JSON.parse(process.env.DUCKE_CONFIG_JSON || '{}');
const total = Math.max(1, Math.min(20, Number(cfg.itemCount) || 2));

const emit = (ev) => process.stdout.write(JSON.stringify(ev) + '\n');

emit({ type: 'log', level: 'info', message: `Starting demo scrape (mode=${mode}, total=${total})` });

const downloads = [];
for (let i = 1; i <= total; i++) {
  emit({
    type: 'progress',
    stage: 'scanning',
    current: i,
    total,
    message: `Collecting item ${i}/${total}`
  });
  const hex = String(i).padStart(40, '0');
  downloads.push({
    title: `Example Game ${i} [Portable]`,
    uris: [`magnet:?xt=urn:btih:${hex}`],
    uploadDate: new Date().toISOString(),
    fileSize: `${i * 2}.5 GB`
  });
}

const payload = {
  name: 'Minimal Node Demo',
  downloads
};

fs.mkdirSync(path.dirname(outputPath), { recursive: true });
const tmpPath = `${outputPath}.tmp`;
fs.writeFileSync(tmpPath, JSON.stringify(payload, null, 2), 'utf8');
fs.renameSync(tmpPath, outputPath);

emit({ type: 'result', items: downloads.length });
