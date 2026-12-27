import { readFileSync } from 'node:fs'
import type { Fixture } from './global-setup'

export const fx: Fixture = JSON.parse(readFileSync('e2e/.run/fixture.json', 'utf8'))
