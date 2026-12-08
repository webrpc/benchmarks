import { build } from 'esbuild'

const entries = ['server', 'client']
await Promise.all(entries.map((name) => build({
  entryPoints: [`${name}.ts`],
  outfile: `dist/${name}.js`,
  bundle: true,
  // undici uses CommonJS require() for node builtins, which breaks when bundled as ESM.
  external: ['undici'],
  platform: 'node',
  target: 'node22',
  format: 'esm',
  banner: { js: '#!/usr/bin/env node' },
  logLevel: 'warning',
})))
