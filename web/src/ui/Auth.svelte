<script lang="ts">
  import { fly, slide } from 'svelte/transition'
  import { ApiError, call } from '../lib/api'
  import { app } from '../lib/app.svelte'
  import { errorText, lang, setLang, t } from '../lib/i18n.svelte'
  import type { User } from '../lib/types'
  import Password from './Password.svelte'

  let username = $state(app.expired ? (app.user?.username ?? '') : '')
  let password = $state('')
  let code = $state('')
  let needCode = $state(false)
  let busy = $state(false)
  let error = $state('')
  let link = $state.raw<{ reset: boolean; username: string }>()
  let linkBroken = $state('')

  const token = app.route.link?.token
  if (app.phase === 'link')
    call<{ reset: boolean; username: string }>('POST', '/api/link', { token })
      .then((l) => (link = l))
      .catch((e) => (linkBroken = errorText(e)))

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    busy = true
    error = ''
    try {
      const path = app.phase === 'setup' ? '/api/setup' : app.phase === 'link' ? '/api/link/accept' : '/api/login'
      const { user } = await call<{ user: User }>('POST', path, { username, password, code, token })
      await app.signedIn(user)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'code_required') needCode = true
      else error = errorText(err)
    } finally {
      busy = false
    }
  }

  const heading = $derived(app.phase === 'setup' ? t('setupTitle') : app.phase === 'link' ? t(link?.reset ? 'resetTitle' : 'inviteTitle') : 'Notes')
  const focus = (el: HTMLElement) => el.focus()
</script>

<main>
  <div class="slip" in:fly={{ y: 24, duration: 420 }}>
    <img src="/icon.svg" alt="" width="60" height="60" />
    <h1>{heading}</h1>
    {#if linkBroken}
      <p class="error" role="alert">{linkBroken}</p>
      <a class="btn" href="/" onclick={() => location.replace('/')}>{t('signIn')}</a>
    {:else if app.phase !== 'link' || link}
      {#if app.phase === 'setup'}<p>{t('setupText')}</p>{/if}
      {#if link}<p>{link.reset ? t('resetText', { name: link.username }) : t('inviteText')}</p>{/if}
      {#if app.phase === 'login' && app.expired}<p>{t('sessionExpired')}</p>{/if}
      <form onsubmit={submit}>
        {#if app.phase === 'setup'}
          <label class="field">
            <span>{t('setupCode')}</span>
            <input class="input" bind:value={code} required autocomplete="off" autocapitalize="off" spellcheck="false" {@attach focus} />
          </label>
        {/if}
        {#if !link?.reset}
          <label class="field">
            <span>{t('username')}</span>
            <input class="input" bind:value={username} required autocomplete="username" autocapitalize="off" spellcheck="false" maxlength="64" />
          </label>
        {/if}
        <Password bind:value={password} label={t(link?.reset ? 'newPassword' : 'password')} fresh={app.phase !== 'login'} hint={app.phase === 'login' ? undefined : t('passwordHint')} />
        {#if needCode}
          <label class="field" transition:slide={{ duration: 220 }}>
            <span>{t('code')}</span>
            <input class="input code" bind:value={code} required autocomplete="one-time-code" autocapitalize="off" spellcheck="false" {@attach focus} />
            <small>{t('codeHint')}</small>
          </label>
        {/if}
        {#if error}<p class="error" role="alert" transition:slide={{ duration: 180 }}>{error}</p>{/if}
        <button class="btn primary" disabled={busy}>
          {app.phase === 'login' ? t('signIn') : link?.reset ? t('setPassword') : t('createAccount')}
        </button>
      </form>
    {/if}
  </div>
  <button class="lang" lang={lang() === 'sk' ? 'en' : 'sk'} onclick={() => setLang(lang() === 'sk' ? 'en' : 'sk')}>{lang() === 'sk' ? 'English' : 'Slovenčina'}</button>
</main>

<style>
  main { min-height: 100dvh; display: grid; place-content: center; justify-items: center; gap: 1rem; padding: 1.25rem; }
  .slip {
    position: relative; width: min(400px, calc(100vw - 2.5rem)); padding: 2rem 1.75rem 1.75rem; display: grid; gap: .9rem; justify-items: start;
    background: var(--surface); border-radius: 20px; box-shadow: var(--shadow-2); clip-path: polygon(-30px -30px, calc(100% - 44px) -30px, calc(100% - 44px) 0, 100% 44px, calc(100% + 30px) 44px, calc(100% + 30px) calc(100% + 30px), -30px calc(100% + 30px));
  }
  .slip::after { content: ''; position: absolute; top: 0; right: 0; width: 44px; height: 44px; background: var(--accent); clip-path: polygon(0 0, 100% 100%, 0 100%); border-bottom-left-radius: 12px; }
  h1 { font-size: 1.75rem; }
  p { color: var(--muted); }
  form { display: grid; gap: 1rem; width: 100%; margin-top: .25rem; }
  form .btn { margin-top: .25rem; min-height: 48px; }
  .code { font-variant-numeric: tabular-nums; letter-spacing: .12em; }
  .error { color: var(--accent); font-weight: 500; }
  .lang { color: var(--muted); padding: .6rem 1rem; text-decoration: underline; text-underline-offset: 3px; }
</style>
