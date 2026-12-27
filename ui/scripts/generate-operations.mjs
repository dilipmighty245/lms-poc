import { mkdir, readFile, writeFile } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { parse } from 'yaml'

const spec = parse(await readFile(new URL('../../backend/api/openapi.yaml', import.meta.url), 'utf8'))
const operations = []
for (const [path, pathItem] of Object.entries(spec.paths)) {
  for (const method of ['get', 'post', 'put', 'patch', 'delete']) {
    const operation = pathItem[method]
    if (!operation) continue
    const typeName = operation.operationId[0].toUpperCase() + operation.operationId.slice(1)
    operations.push({ id: operation.operationId, method: method.toUpperCase(), path, typeName })
  }
}

const imports = operations.flatMap(({ typeName }) => [`${typeName}Data`, `${typeName}Response`])
const lines = [
  '// This file is generated from ../backend/api/openapi.yaml by scripts/generate-operations.mjs.',
  `import type { ${imports.join(', ')} } from './types.gen'`,
  '',
  'export const operations = {',
  ...operations.map(({ id, method, path }) => `  ${JSON.stringify(id)}: { method: ${JSON.stringify(method)}, path: ${JSON.stringify(path)} },`),
  '} as const',
  '',
  'export type OperationTypes = {',
  ...operations.map(({ id, typeName }) => `  ${JSON.stringify(id)}: { data: ${typeName}Data; response: ${typeName}Response }`),
  '}',
  '',
]

const output = resolve(process.argv[2] ?? 'src/generated/operations.gen.ts')
await mkdir(dirname(output), { recursive: true })
await writeFile(output, lines.join('\n'))
