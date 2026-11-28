// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { FR } from './fr'

let store: Record<string, string>
function stubStorage () {
  store = {}
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store[k] ?? null,
    setItem: (k: string, v: unknown) => { store[k] = String(v) },
  })
}

async function fresh (saved?: string) {
  stubStorage()
  if (saved) {store.locale = saved}
  vi.resetModules()
  return import('./index')
}

describe('i18n', () => {
  beforeEach(stubStorage)

  it('defaults to English', async () => {
    const m = await fresh()
    expect(m.locale.value).toBe('en')
    expect(m.t('Language')).toBe('Language')
    expect(document.documentElement.lang).toBe('en')
  })

  it('switches to French, remembers it, and a reload keeps it', async () => {
    const m = await fresh()
    m.setLocale('fr')
    expect(m.t('Language')).toBe('Langue')
    expect(store.locale).toBe('fr')
    expect((await fresh('fr')).locale.value).toBe('fr')
  })

  it('shows English for anything but French', async () => {
    const m = await fresh()
    const cases: Array<[string, string]> = [['fr', 'fr'], ['de', 'en'], ['', 'en'], ['fr', 'fr'], ['EN', 'en']]
    for (const [value, want] of cases) {
      m.setLocale(value)
      expect(m.locale.value).toBe(want)
    }
  })

  it('ignores a bad saved value', async () => {
    expect((await fresh('de')).locale.value).toBe('en')
  })

  it('shows English for untranslated text and fills placeholders', async () => {
    const m = await fresh()
    expect(m.t('Nope {n}', { n: 3 })).toBe('Nope 3')
  })

  it('keeps every placeholder in each French string', () => {
    for (const [en, fr] of Object.entries(FR)) {
      const ph = (s: string) => (s.match(/\{\w+\}/g) || []).sort().join()
      expect(ph(fr), en).toBe(ph(en))
    }
  })
})
