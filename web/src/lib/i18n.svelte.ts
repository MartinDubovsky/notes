import { ApiError } from './api'
import { en, sk, type Entry, type Key } from './dict'

export type Lang = 'sk' | 'en'

const stored = (): Lang => {
  const s = localStorage.getItem('lang')
  if (s === 'sk' || s === 'en') return s
  return /^(sk|cs)\b/i.test(navigator.language) ? 'sk' : 'en'
}

const state = $state({ lang: stored() })

export const lang = () => state.lang

export function setLang(l: Lang) {
  state.lang = l
  localStorage.setItem('lang', l)
  document.documentElement.lang = l
}

/** Formatters are slow to make, so each is made once. */
function once<A extends string[], T>(make: (...args: A) => T): (...args: A) => T {
  const made = new Map<string, T>()
  return (...args) => {
    const key = args.join()
    if (!made.has(key)) made.set(key, make(...args))
    return made.get(key)!
  }
}
const plural = once((l: string) => new Intl.PluralRules(l))
const FORMATS = {
  time: { hour: 'numeric', minute: '2-digit' },
  day: { day: 'numeric', month: 'short' },
  year: { day: 'numeric', month: 'short', year: 'numeric' },
  full: { dateStyle: 'medium', timeStyle: 'short' },
} satisfies Record<string, Intl.DateTimeFormatOptions>
const format = once((l: string, f: keyof typeof FORMATS) => new Intl.DateTimeFormat(l, FORMATS[f]))

export function t(key: Key, params: Record<string, string | number> = {}): string {
  const e: Entry = (state.lang === 'sk' ? sk : en)[key]
  const s = typeof e === 'string' ? e : (e[plural(state.lang).select(Number(params.n ?? 0))] ?? e.other ?? '')
  return s.replace(/\{(\w+)\}/g, (_, k: string) => String(params[k] ?? ''))
}

export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) return t('err_internal')
  const key = `err_${err.code}` as Key
  return key in sk ? t(key, { wait: Number(err.body.wait ?? 60) }) : t('err_internal')
}

export function when(ms: number): string {
  const d = new Date(ms)
  const now = new Date()
  const today = d.toDateString() === now.toDateString()
  return format(state.lang, today ? 'time' : d.getFullYear() === now.getFullYear() ? 'day' : 'year').format(d)
}

export function whenFull(ms: number): string {
  return format(state.lang, 'full').format(ms)
}
