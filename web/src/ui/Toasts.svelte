<script lang="ts">
  import { flip } from 'svelte/animate'
  import { fly } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'

  // Shown as a popover, so that messages also appear above an open editor.
  let host: HTMLElement
  $effect(() => {
    if (app.toasts.length === 0 && !app.updateReady) return
    if (host.matches(':popover-open')) host.hidePopover()
    host.showPopover()
  })

  async function update() {
    const reg = await navigator.serviceWorker.getRegistration()
    navigator.serviceWorker.addEventListener('controllerchange', () => location.reload(), { once: true })
    if (reg?.waiting) reg.waiting.postMessage('update')
    else location.reload()
  }
</script>

<div class="toasts" bind:this={host} popover="manual" role="status">
  {#each app.toasts as x (x.id)}
    <div class="toast" animate:flip={{ duration: 200 }} in:fly={{ y: 40, duration: 260 }} out:fly={{ y: 20, duration: 160 }}>
      <span>{x.text}</span>
      {#if x.action}<button onclick={() => (x.action!.run(), app.dismiss(x.id))}>{x.action.label}</button>{/if}
    </div>
  {/each}
  {#if app.updateReady}
    <div class="toast" in:fly={{ y: 40, duration: 260 }}><span>{t('updateReady')}</span><button onclick={update}>{t('reload')}</button></div>
  {/if}
</div>

<style>
  .toasts {
    position: fixed; inset: auto auto calc(1.25rem + var(--bar, 0px) + env(safe-area-inset-bottom)) 50%; translate: -50% 0; margin: 0; padding: 0; border: 0; background: none;
    width: max-content; max-width: calc(100vw - 2rem); overflow: visible; pointer-events: none; gap: .5rem; justify-items: center;
  }
  .toasts:popover-open { display: grid; }
  .toast {
    pointer-events: auto; display: flex; align-items: center; gap: .5rem; min-height: 48px; padding: .35rem .5rem .35rem 1.1rem; border-radius: 14px;
    background: var(--ink); color: var(--bg); box-shadow: var(--shadow-2);
  }
  span { padding: .4rem .6rem .4rem 0; }
  button { font-weight: 700; padding: .5rem .8rem; border-radius: 10px; color: var(--bg); text-decoration: underline; text-underline-offset: 3px; }
  @media (max-width: 719px) { .toasts { --bar: 68px; } }
</style>
