<script lang="ts" module>
  let prompt: BeforeInstallPromptEvent | undefined = $state.raw()
  addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    prompt = e as BeforeInstallPromptEvent
  })
</script>

<script lang="ts">
  import { app } from '../lib/app.svelte'
  import { lang, setLang, t } from '../lib/i18n.svelte'
  import { size } from '../lib/util'
  import Choice from './Choice.svelte'
  import Icon from './Icon.svelte'

  type Theme = 'auto' | 'light' | 'dark'
  let theme = $state((localStorage.getItem('theme') ?? 'auto') as Theme)
  const standalone = matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true
  const ios = /iP(hone|ad|od)/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

  function setTheme(v: Theme) {
    theme = v
    localStorage.setItem('theme', v)
    window.applyTheme()
  }
  async function install() {
    if ((await prompt?.prompt())?.outcome === 'accepted') prompt = undefined
  }
</script>

<section>
  <h3>{t('theme')}</h3>
  <Choice label={t('theme')} value={theme} onpick={setTheme} options={[{ value: 'auto', text: t('themeAuto') }, { value: 'light', text: t('themeLight') }, { value: 'dark', text: t('themeDark') }]} />
</section>
<section>
  <h3>{t('language')}</h3>
  <Choice label={t('language')} value={lang()} onpick={setLang} options={[{ value: 'sk', text: 'Slovenčina' }, { value: 'en', text: 'English' }]} />
</section>
<section>
  <h3>{t('install')}</h3>
  {#if standalone}<p>{t('installed')}</p>
  {:else}
    <p>{t('installText')}</p>
    {#if prompt}<button class="btn primary" onclick={install}><Icon name="download" size={20} />{t('installButton')}</button>
    {:else}<p class="hint">{!isSecureContext ? t('installHttps') : ios ? t('installIos') : t('installOther')}</p>{/if}
  {/if}
</section>
<section class="keys">
  <h3>{t('shortcuts')}</h3>
  <dl>
    {#each [['N', 'keyNew'], ['L', 'keyList'], ['/', 'keySearch'], ['Esc', 'keyClose'], ['E', 'keyArchive'], ['F', 'keyPin'], ['#', 'keyTrash']] as const as [k, text] (k)}<dt><kbd>{k}</kbd></dt><dd>{t(text)}</dd>{/each}
  </dl>
</section>
<section>
  {#if app.limits.quota}<p class="hint">{t('usage', { used: size([...app.notes.values()].reduce((s, n) => s + n.files.reduce((a, f) => a + f.size, 0), 0), lang()), max: size(app.limits.quota, lang()) })}</p>{/if}
  <button class="btn" onclick={() => app.signOut()}>{t('signOut')} ({app.user?.username})</button>
</section>

<style>
  kbd { display: inline-block; min-width: 1.9rem; padding: .05rem .5rem; border-radius: 7px; border: 1.5px solid var(--line); text-align: center; font: 600 .86rem var(--sans); color: var(--ink); }
  @media (hover: none) { .keys { display: none; } }
</style>
