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

export function t(key: Key, params: Record<string, string | number> = {}): string {
  const e: Entry = (state.lang === 'sk' ? sk : en)[key]
  const s = typeof e === 'string' ? e : (e[new Intl.PluralRules(state.lang).select(Number(params.n ?? 0))] ?? e.other ?? '')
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
  return new Intl.DateTimeFormat(
    state.lang,
    today ? { hour: 'numeric', minute: '2-digit' } : { day: 'numeric', month: 'short', ...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) },
  ).format(d)
}

export function whenFull(ms: number): string {
  return new Intl.DateTimeFormat(state.lang, { dateStyle: 'medium', timeStyle: 'short' }).format(ms)
}
