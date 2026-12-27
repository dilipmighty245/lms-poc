import { defineConfig } from '@hey-api/openapi-ts'

export default defineConfig({
  input: '../backend/api/openapi.yaml',
  output: 'src/generated',
  plugins: ['@hey-api/typescript'],
})
