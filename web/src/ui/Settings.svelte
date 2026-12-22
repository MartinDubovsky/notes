<script lang="ts">
  import { fly } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import SettingsBackup from './SettingsBackup.svelte'
  import SettingsData from './SettingsData.svelte'
  import SettingsGeneral from './SettingsGeneral.svelte'
  import SettingsSecurity from './SettingsSecurity.svelte'
  import SettingsUsers from './SettingsUsers.svelte'

  const tabs = $derived([
    { id: 'general', text: t('tabGeneral'), icon: 'settings' as IconName, view: SettingsGeneral },
    { id: 'security', text: t('tabSecurity'), icon: 'key' as IconName, view: SettingsSecurity },
    { id: 'data', text: t('tabData'), icon: 'download' as IconName, view: SettingsData },
    ...(app.user?.admin
      ? [
          { id: 'users', text: t('tabUsers'), icon: 'user' as IconName, view: SettingsUsers },
          { id: 'backup', text: t('tabBackup'), icon: 'archive' as IconName, view: SettingsBackup },
        ]
      : []),
  ])
  let current = $state('general')
  const View = $derived(tabs.find((x) => x.id === current)!.view)
  let dialog: HTMLDialogElement
  $effect(() => dialog.showModal())
  const close = () => app.leave({ view: app.route.view, label: app.route.label })
</script>

<dialog bind:this={dialog} aria-label={t('settings')} oncancel={(e) => (e.preventDefault(), e.target === dialog && close())} onclick={(e) => e.target === dialog && close()}>
  <div class="frame">
    <header><h2>{t('settings')}</h2><button class="icon-btn" aria-label={t('close')} onclick={close}><Icon name="close" /></button></header>
    <div class="tabs" role="tablist">
      {#each tabs as x (x.id)}
        <button role="tab" id="tab-{x.id}" aria-selected={current === x.id} aria-controls="panel" onclick={() => (current = x.id)}><Icon name={x.icon} size={20} />{x.text}</button>
      {/each}
    </div>
    <div class="panel" role="tabpanel" id="panel" aria-labelledby="tab-{current}">
      {#key current}<div in:fly={{ y: 10, duration: 220 }}><View /></div>{/key}
    </div>
  </div>
</dialog>

<style>
  dialog { margin: auto; width: min(820px, calc(100vw - 2.5rem)); height: min(660px, 88dvh); border-radius: 20px; background: var(--raised); box-shadow: var(--shadow-3); overflow: hidden; }
  dialog[open] { animation: rise .26s var(--ease); }
  dialog::backdrop { background: var(--scrim); animation: show .2s; }
  .frame { height: 100%; display: grid; grid-template: auto 1fr / 225px minmax(0, 1fr); }
  header { grid-column: 1 / -1; display: flex; justify-content: space-between; align-items: center; padding: 1rem 1rem .75rem 1.5rem; }
  .tabs { padding: .25rem .75rem; display: flex; flex-direction: column; gap: .15rem; }
  .tabs button { display: flex; align-items: center; gap: .75rem; min-height: 44px; padding: .4rem .8rem; border-radius: 12px; text-align: left; font-weight: 500; white-space: nowrap; transition: background-color .15s; }
  .tabs button:hover { background: var(--hover); }
  .tabs button[aria-selected='true'] { background: var(--ink); color: var(--bg); }
  .panel { overflow-y: auto; padding: .25rem 1.5rem 2rem 1rem; overscroll-behavior: contain; }
  .panel :global(section) { display: grid; gap: .75rem; padding: .25rem 0 1.5rem; justify-items: start; }
  .panel :global(section + section) { border-top: 1px solid var(--line); padding-top: 1.35rem; }
  .panel :global(h3) { font-size: 1.12rem; }
  .panel :global(p) { max-width: 60ch; }
  .panel :global(.warn) { background: var(--warn-bg); color: var(--warn-ink); padding: .7rem .9rem; border-radius: 12px; }
  .panel :global(.rows) { width: 100%; display: grid; gap: .5rem; }
  .panel :global(.rows li) { display: flex; flex-wrap: wrap; align-items: center; gap: .3rem .75rem; padding: .65rem .5rem .65rem .9rem; border-radius: 12px; background: var(--hover); }
  .panel :global(.rows li > span) { flex: 1 1 180px; min-width: 0; overflow-wrap: anywhere; }
  .panel :global(.rows small) { display: block; color: var(--muted); }
  .panel :global(dl) { display: grid; grid-template-columns: auto 1fr; gap: .3rem 1.25rem; }
  .panel :global(dt) { color: var(--muted); }
  .panel :global(code) { font: 500 .92rem/1.5 ui-monospace, 'SF Mono', Menlo, Consolas, monospace; background: var(--sunken); padding: .5rem .7rem; border-radius: 10px; overflow-wrap: anywhere; user-select: all; }
  @keyframes rise { from { opacity: 0; transform: translateY(20px) scale(.98); } }
  @keyframes show { from { opacity: 0; } }
  @media (max-width: 719px) {
    dialog { width: 100vw; height: 100dvh; border-radius: 0; margin: 0; }
    .frame { grid-template: auto auto 1fr / minmax(0, 1fr); }
    header { padding: calc(.6rem + env(safe-area-inset-top)) .6rem .4rem 1.1rem; }
    .tabs { flex-direction: row; overflow-x: auto; scrollbar-width: none; padding: .25rem .75rem .75rem; gap: .35rem; }
    .panel { padding: .25rem 1.1rem calc(2rem + env(safe-area-inset-bottom)); }
  }
</style>
