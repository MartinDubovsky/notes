<script lang="ts">
  import { slide } from 'svelte/transition'
  import { send } from '../lib/api'
  import { app } from '../lib/app.svelte'
  import { errorText, lang, t } from '../lib/i18n.svelte'
  import { size } from '../lib/util'
  import Icon from './Icon.svelte'

  interface Report { notes: number; files: number; labels: number; skipped: number; failed: number; missing: string[]; overQuota: boolean }
  let input: HTMLInputElement
  let part = $state(-1)
  let error = $state('')
  let report = $state.raw<Report>()

  async function run(e: Event & { currentTarget: HTMLInputElement }) {
    const f = e.currentTarget.files?.[0]
    e.currentTarget.value = ''
    if (!f) return
    error = ''
    report = undefined
    if (f.size > app.limits.maxImport) return void (error = t('tooBig', { name: f.name, max: size(app.limits.maxImport, lang()) }))
    part = 0
    try {
      report = await send<Report>('/api/import', f, 'application/zip', (p) => (part = p))
      void app.syncNow()
    } catch (err) {
      error = errorText(err)
    }
    part = -1
  }

  async function save() {
    await app.syncNow()
    if (app.pending) return app.toast(t('exportUnsynced'))
    const a = document.createElement('a')
    a.href = '/api/export'
    a.download = ''
    a.click()
  }
</script>

<section>
  <h3>{t('importTitle')}</h3>
  <p>{t('importText')}</p>
  <details><summary>{t('importHow')}</summary><p>{t('importSteps')}</p></details>
  <button class="btn primary" disabled={part >= 0} onclick={() => input.click()}><Icon name="upload" size={20} />{t('importButton')}</button>
  <input bind:this={input} type="file" accept=".zip,application/zip" hidden onchange={run} />
  {#if part >= 0}
    <div class="progress" transition:slide={{ duration: 180 }} role="status">
      <span class={['bar', { busy: part >= 1 }]}><i style:width="{part * 100}%"></i></span>
      {part < 1 ? t('importUploading', { part: Math.round(part * 100) }) : t('importWorking')}
    </div>
  {/if}
  {#if error}<p class="error" role="alert" transition:slide>{error}</p>{/if}
  {#if report}
    <div class="report" in:slide role="status">
      <p><b>{t('importDone')}</b></p>
      <dl>
        <dt>{t('importNotes')}</dt><dd>{report.notes}</dd>
        <dt>{t('importFiles')}</dt><dd>{report.files}</dd>
        <dt>{t('importLabels')}</dt><dd>{report.labels}</dd>
        {#if report.skipped}<dt>{t('importSkipped')}</dt><dd>{report.skipped}</dd>{/if}
        {#if report.failed}<dt>{t('importFailed')}</dt><dd>{report.failed}</dd>{/if}
      </dl>
      {#if report.overQuota}<p class="warn">{t('importQuota')}</p>{/if}
      {#if report.missing.length}<details><summary>{t('importMissing')} {report.missing.length}</summary><p>{report.missing.join(', ')}</p></details>{/if}
    </div>
  {/if}
</section>
<section>
  <h3>{t('exportTitle')}</h3>
  <p>{t('exportText')}</p>
  <button class="btn" onclick={save}><Icon name="download" size={20} />{t('exportButton')}</button>
</section>

<style>
  summary { cursor: pointer; font-weight: 550; padding: .3rem 0; }
  details p { color: var(--muted); }
  .progress { width: 100%; display: grid; gap: .4rem; color: var(--muted); }
  .bar { height: 8px; border-radius: 4px; background: var(--sunken); overflow: hidden; }
  .bar i { display: block; height: 100%; border-radius: 4px; background: var(--accent); transition: width .2s; }
  .busy i { animation: breathe 1.1s ease-in-out infinite alternate; }
  @keyframes breathe { to { opacity: .4; } }
  .report { display: grid; gap: .6rem; padding: 1rem; border-radius: 14px; background: var(--hover); width: 100%; }
  dd { font-variant-numeric: tabular-nums; }
  .error { color: var(--accent); font-weight: 500; }
</style>
