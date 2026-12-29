<script lang="ts">
  import { call } from '../lib/api'
  import { app } from '../lib/app.svelte'
  import { lang, t, whenFull } from '../lib/i18n.svelte'
  import { size } from '../lib/util'
  import Icon from './Icon.svelte'

  interface Status { lastOk: number; lastError: string; snapshots: number; size: number; sameDisk: boolean; hasKey: boolean; keySaved: boolean; running: boolean }
  let status = $state.raw<Status>()
  let key = $state('')
  let running = $state(false)
  let alive = true
  $effect(() => () => void (alive = false))

  async function load() {
    try {
      status = await call<Status>('GET', '/api/admin/backup')
    } catch (err) {
      app.fail(err)
    }
  }
  void load()

  async function run() {
    const before = status?.lastOk
    running = true
    try {
      await call('POST', '/api/admin/backup/run')
      do {
        await new Promise((r) => setTimeout(r, 700))
        await load()
      } while (alive && status?.running)
      if (alive && status && status.lastOk !== before && !status.lastError) app.toast(t('backupDone'))
    } catch (err) {
      app.fail(err)
    }
    running = false
  }
  async function reveal() {
    const password = await app.askPassword(t('backupKey'), t('backupKeyShow'))
    if (password === false) return
    try {
      key = (await call<{ key: string }>('POST', '/api/admin/backup/key', { password })).key
      await load()
    } catch (err) {
      app.fail(err)
    }
  }
</script>

<section>
  <h3>{t('tabBackup')}</h3>
  <p>{t('backupText')}</p>
  {#if status}
    {#if status.lastError}<p class="warn">{t('backupFailed', { error: status.lastError })}</p>{/if}
    {#if status.sameDisk}<p class="warn">{t('backupSameDisk')}</p>{/if}
    <dl>
      <dt>{t('backupLast')}</dt><dd>{status.lastOk ? whenFull(status.lastOk) : t('backupNever')}</dd>
      <dt>{t('backupCount')}</dt><dd>{status.snapshots}</dd>
      <dt>{t('backupSize')}</dt><dd>{size(status.size, lang())}</dd>
    </dl>
  {/if}
  <button class="btn primary" disabled={running} onclick={run}><Icon name="archive" size={20} />{t(running ? 'backupRunning' : 'backupNow')}</button>
</section>
{#if status}
  <section>
    <h3>{t('backupKey')}</h3>
    {#if status.hasKey}
      <p>{t('backupKeyText')}</p>
      {#if !status.keySaved}<p class="warn">{t('backupKeyWarn')}</p>{/if}
      {#if key}
        <code>{key}</code>
        <button class="btn" onclick={() => navigator.clipboard.writeText(key).then(() => app.toast(t('copied')))}><Icon name="copy" size={20} />{t('copy')}</button>
      {:else}<button class="btn" onclick={reveal}><Icon name="key" size={20} />{t('backupKeyShow')}</button>{/if}
    {:else}<p>{t('backupKeyElsewhere')}</p>{/if}
  </section>
{/if}
