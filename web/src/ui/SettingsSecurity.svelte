<script lang="ts">
  import { slide } from 'svelte/transition'
  import { renderSVG } from 'uqr'
  import { call } from '../lib/api'
  import { app } from '../lib/app.svelte'
  import { errorText, t, when } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import Password from './Password.svelte'

  interface Device { id: string; seenAt: number; ip: string; agent: string; current: boolean }

  let current = $state('')
  let next = $state('')
  let error = $state('')
  let busy = $state(false)
  let devices = $state.raw<Device[]>([])
  let setup = $state.raw<{ secret: string; image: string }>()
  let code = $state('')
  let codeError = $state('')
  let codes = $state.raw<string[]>()

  const load = () => call<Device[]>('GET', '/api/sessions').then((d) => (devices = d)).catch(() => {})
  void load()

  async function change(e: SubmitEvent) {
    e.preventDefault()
    busy = true
    error = ''
    try {
      await call('POST', '/api/password', { password: current, new: next })
      current = next = ''
      app.toast(t('passwordChanged'))
      void load()
    } catch (err) {
      error = errorText(err)
    }
    busy = false
  }

  async function enable() {
    const password = await app.askPassword(t('totp'), t('continue'))
    if (password === false) return
    try {
      const r = await call<{ secret: string; url: string }>('POST', '/api/totp/start', { password })
      // An image from a data address: markup never enters the page.
      setup = { secret: r.secret, image: `data:image/svg+xml,${encodeURIComponent(renderSVG(r.url, { border: 2 }))}` }
      code = codeError = ''
    } catch (err) {
      app.fail(err)
    }
  }
  async function confirm(e: SubmitEvent) {
    e.preventDefault()
    try {
      codes = (await call<{ codes: string[] }>('POST', '/api/totp/enable', { code })).codes
      setup = undefined
      app.user = { ...app.user!, totp: true }
      app.toast(t('totpEnabled'))
    } catch (err) {
      codeError = errorText(err)
    }
  }
  async function disable() {
    const password = await app.askPassword(t('totpDisable'), t('totpDisable'), true)
    if (password === false) return
    try {
      await call('POST', '/api/totp/disable', { password })
      app.user = { ...app.user!, totp: false }
      codes = undefined
      app.toast(t('totpDisabled'))
    } catch (err) {
      app.fail(err)
    }
  }
  async function end(id: string) {
    try {
      await call('DELETE', `/api/sessions/${id}`)
      devices = devices.filter((d) => d.id !== id)
    } catch (err) {
      app.fail(err)
    }
  }
  function describe(ua: string) {
    const os = /iPhone|iPad/.exec(ua)?.[0] ?? /Android|Windows|Mac OS|Linux/.exec(ua)?.[0] ?? '?'
    const browser = /Edg|OPR|Firefox|Chrome|Safari/.exec(ua)?.[0] ?? '?'
    return `${{ Edg: 'Edge', OPR: 'Opera' }[browser] ?? browser}, ${os === 'Mac OS' ? 'macOS' : os}`
  }
</script>

<section>
  <h3>{t('totp')}</h3>
  <p>{t(app.user?.totp ? 'totpOn' : 'totpOff')}</p>
  {#if codes}
    <div class="codes" in:slide>
      <h3>{t('recoveryCodes')}</h3>
      <p class="warn">{t('recoveryText')}</p>
      <code>{#each codes as c (c)}<span>{c}</span>{/each}</code>
      <button class="btn" onclick={() => navigator.clipboard.writeText(codes!.join('\n')).then(() => app.toast(t('copied')))}><Icon name="copy" size={20} />{t('copy')}</button>
    </div>
  {:else if setup}
    <form class="setup" onsubmit={confirm} in:slide>
      <p>{t('totpScan')}</p>
      <img src={setup.image} alt="QR" width="190" height="190" />
      <p class="hint">{t('totpManual')}</p>
      <code>{setup.secret}</code>
      <label class="field"><span>{t('code')}</span><input class="input" bind:value={code} inputmode="numeric" autocomplete="one-time-code" maxlength="7" required /></label>
      {#if codeError}<p class="error" role="alert">{codeError}</p>{/if}
      <button class="btn primary">{t('totpConfirm')}</button>
    </form>
  {:else if app.user?.totp}<button class="btn" onclick={disable}>{t('totpDisable')}</button>
  {:else}<button class="btn primary" onclick={enable}>{t('totpEnable')}</button>{/if}
</section>
<section>
  <h3>{t('changePassword')}</h3>
  <form onsubmit={change}>
    <input type="text" autocomplete="username" value={app.user?.username} hidden readonly />
    <Password bind:value={current} label={t('currentPassword')} />
    <Password bind:value={next} label={t('newPassword')} hint={t('passwordHint')} fresh />
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="btn" disabled={busy}>{t('changePassword')}</button>
  </form>
</section>
<section>
  <h3>{t('devices')}</h3>
  <ul class="rows">
    {#each devices as d (d.id)}
      <li transition:slide={{ duration: 180 }}>
        <Icon name="device" />
        <span>{describe(d.agent)}<small>{d.ip}, {d.current ? t('thisDevice') : t('lastSeen', { when: when(d.seenAt) })}</small></span>
        {#if !d.current}<button class="btn" onclick={() => end(d.id)}>{t('endSession')}</button>{/if}
      </li>
    {/each}
  </ul>
</section>

<style>
  form, .codes { display: grid; gap: .9rem; width: min(360px, 100%); justify-items: start; }
  form :global(.field) { width: 100%; }
  img { border-radius: 12px; background: #fff; }
  .codes code { display: grid; grid-template-columns: 1fr; width: 100%; }
  .error { color: var(--accent); font-weight: 500; }
</style>
