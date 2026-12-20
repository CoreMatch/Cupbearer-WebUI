// Prepare the production output without modifying the tracked development copies.
import { createHash } from 'node:crypto';
import { mkdir, writeFile } from 'node:fs/promises';

// One manifest checks the pair of files even if main changes mid-build.
async function download(path) {
  const url = `https://raw.githubusercontent.com/CoreMatch/Cupbearer/main/brand/${path}`;
  for (let attempt = 1; ; attempt++) {
    try {
      const response = await fetch(url, { signal: AbortSignal.timeout(15000) });
      if (!response.ok) throw new Error(`${url}: HTTP ${response.status}`);
      return Buffer.from(await response.arrayBuffer());
    } catch (error) {
      if (attempt === 3) throw error;
      await new Promise(resolve => setTimeout(resolve, attempt * 1000));
    }
  }
}

async function copyBrand(read, id, variant, favicon) {
  const manifest = JSON.parse(await read(`${id}-manifest.json`));
  const symbol = `${id}-symbol-${variant}.svg`;
  const files = [[`svg/${symbol}`, `brand/${symbol}`], ['favicon/favicon.ico', favicon]];
  await mkdir('dist/brand', { recursive: true });
  await Promise.all(files.map(async ([source, target]) => {
    const data = await read(source);
    const hash = createHash('sha256').update(data).digest('hex');
    if (hash !== manifest.files.find(file => file.path === source)?.sha256) {
      throw new Error(`Brand manifest mismatch for ${id}/${source}`);
    }
    await writeFile(`dist/${target}`, data);
    console.log(`[brand] ${target} ${hash}`);
  }));
}

await copyBrand(download, 'ha-cupbearer', 'reverse-white', 'favicon.ico');
