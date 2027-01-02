import { build } from 'esbuild';
import { copyFile, mkdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const source = fileURLToPath(new URL('.', import.meta.url));
const out = resolve(process.argv[2] ?? 'dist/hh-applicant');
await mkdir(out, { recursive: true });
await build({ entryPoints: [resolve(source, 'negotiations.ts'), resolve(source, 'popup.ts'), resolve(source, 'bridge.ts'), resolve(source, 'background.ts'), resolve(source, 'auto-letter.ts')], bundle: true, platform: 'browser', outdir: out });
await Promise.all(['manifest.json', 'popup.html', 'popup.css'].map((file) => copyFile(resolve(source, file), resolve(out, file))));
