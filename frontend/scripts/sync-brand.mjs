// Prepare the production output without modifying the tracked development copies.
import { createHash } from 'node:crypto';
import { mkdir, writeFile } from 'node:fs/promises';

async function download(url, headers = {}) {
  for (let attempt = 1; ; attempt++) {
    try {
      const response = await fetch(url, { headers, signal: AbortSignal.timeout(15000) });
      if (!response.ok) throw new Error(`${url}: HTTP ${response.status}`);
      return Buffer.from(await response.arrayBuffer());
    } catch (error) {
      if (attempt === 3) throw error;
      await new Promise(resolve => setTimeout(resolve, attempt * 1000));
    }
  }
}

const repo = 'CoreMatch/Cupbearer';
const revision = (await download(`https://api.github.com/repos/${repo}/commits/main`,
  { Accept: 'application/vnd.github.sha' })).toString().trim();
if (!/^[0-9a-f]{40}$/.test(revision)) throw new Error('Invalid Cupbearer revision');
console.log(`[brand] ${repo}@${revision}`);
const read = path => download(`https://raw.githubusercontent.com/${repo}/${revision}/brand/${path}`);
const manifest = JSON.parse(await read('ha-cupbearer-manifest.json'));
const symbol = 'ha-cupbearer-symbol-reverse-white.svg';
await mkdir('dist/brand', { recursive: true });
for (const [source, target] of [[`svg/${symbol}`, `brand/${symbol}`], ['favicon/favicon.ico', 'favicon.ico']]) {
  const data = await read(source);
  const hash = createHash('sha256').update(data).digest('hex');
  if (hash !== manifest.files.find(file => file.path === source)?.sha256) {
    throw new Error(`Brand manifest mismatch for ${source}`);
  }
  await writeFile(`dist/${target}`, data);
  console.log(`[brand] ${target} ${hash}`);
}
