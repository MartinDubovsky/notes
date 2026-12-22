<script lang="ts">
  import { slide } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'

  let { onclose }: { onclose: () => void } = $props()
  let dialog: HTMLDialogElement
  let fresh = $state('')
  $effect(() => dialog.showModal())

  function add(e: SubmitEvent) {
    e.preventDefault()
    if (app.putLabel(fresh)) fresh = ''
  }
  function rename(e: Event & { currentTarget: HTMLInputElement }, id: string, name: string) {
    if (e.currentTarget.value !== name && !app.putLabel(e.currentTarget.value, id)) e.currentTarget.value = name
  }
  async function remove(id: string, name: string) {
    if (await app.ask(t('labelDeleteAsk', { name }), t('delete'))) app.removeLabel(id)
  }
</script>

<dialog bind:this={dialog} {onclose} onclick={(e) => e.target === dialog && dialog.close()} aria-label={t('labelEdit')}>
  <div class="body">
    <div class="top"><h2>{t('labelEdit')}</h2><button class="icon-btn" aria-label={t('close')} onclick={() => dialog.close()}><Icon name="close" /></button></div>
    <form onsubmit={add}>
      <input class="input" bind:value={fresh} placeholder={t('labelNew')} aria-label={t('labelNew')} maxlength="100" />
      <button class="btn primary" disabled={!fresh.trim()}>{t('add')}</button>
    </form>
    <ul>
      {#each app.labels as l (l.id)}
        <li transition:slide={{ duration: 180 }}>
          <Icon name="label" size={20} />
          <input class="input" value={l.name} aria-label={t('labelName')} maxlength="100" onchange={(e) => rename(e, l.id, l.name)} onkeydown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
          <button class="icon-btn" aria-label="{t('delete')}: {l.name}" onclick={() => remove(l.id, l.name)}><Icon name="trash" /></button>
        </li>
      {/each}
    </ul>
  </div>
</dialog>

<style>
  dialog { margin: auto; width: min(440px, calc(100vw - 2rem)); max-height: 80dvh; border-radius: 20px; background: var(--raised); box-shadow: var(--shadow-3); }
  dialog[open] { animation: rise .24s var(--ease); }
  dialog::backdrop { background: var(--scrim); animation: show .2s; }
  .body { padding: 1.25rem; display: grid; gap: 1rem; }
  .top { display: flex; align-items: center; justify-content: space-between; }
  form { display: flex; gap: .5rem; }
  li { display: flex; align-items: center; gap: .5rem; padding: .2rem 0; }
  li .input { border-color: transparent; background: none; }
  li .input:hover { border-color: var(--line); }
  li .input:focus { border-color: var(--accent); }
  @keyframes rise { from { opacity: 0; transform: translateY(16px) scale(.97); } }
  @keyframes show { from { opacity: 0; } }
</style>
