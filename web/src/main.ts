import { mount } from 'svelte'
import './app.css'
import { app } from './lib/app.svelte'
import { lang } from './lib/i18n.svelte'
import App from './ui/App.svelte'

document.documentElement.lang = lang()
mount(App, { target: document.getElementById('app')! })
void app.start()

if ('serviceWorker' in navigator && import.meta.env.PROD) {
  // The page's policy allows only this one script address for a worker.
  const policy = window.trustedTypes?.createPolicy('notes-worker', { createScriptURL: (s) => (s === '/sw.js' ? s : '') })
  const url = policy ? (policy.createScriptURL('/sw.js') as unknown as string) : '/sw.js'
  navigator.serviceWorker
    .register(url)
    .then((reg) => {
      const offer = (w: ServiceWorker | null) => {
        if (w && navigator.serviceWorker.controller) app.updateReady = true
      }
      offer(reg.waiting)
      reg.addEventListener('updatefound', () => {
        const w = reg.installing
        w?.addEventListener('statechange', () => w.state === 'installed' && offer(w))
      })
      setInterval(() => void reg.update().catch(() => {}), 3600_000)
    })
    .catch(() => {}) // without it only the offline start is missing
}
