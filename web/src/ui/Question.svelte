<script lang="ts">
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import Password from './Password.svelte'

  let dialog = $state<HTMLDialogElement>()
  let password = $state('')

  $effect(() => {
    if (app.question && dialog && !dialog.open) {
      password = ''
      dialog.showModal()
    }
  })

  function answer(v: string | boolean) {
    app.question?.resolve(v)
    app.question = undefined
  }
</script>

{#if app.question}
  {const q = $derived(app.question)}
  <dialog bind:this={dialog} oncancel={(e) => (e.preventDefault(), answer(false))} onclick={(e) => e.target === dialog && answer(false)}>
    <form onsubmit={(e) => (e.preventDefault(), answer(q.password ? password : true))}>
      <p>{q.text}</p>
      {#if q.password}<Password bind:value={password} label={t('confirmPassword')} focus />{/if}
      <div>
        <button type="button" class="btn" onclick={() => answer(false)}>{t('cancel')}</button>
        <button class="btn primary">{q.action}</button>
      </div>
    </form>
  </dialog>
{/if}

<style>
  dialog { margin: auto; width: min(400px, calc(100vw - 2rem)); border-radius: 20px; background: var(--raised); box-shadow: var(--shadow-3); }
  dialog[open] { animation: rise .24s var(--ease); }
  dialog::backdrop { background: var(--scrim); animation: show .2s; }
  form { display: grid; gap: 1.1rem; padding: 1.5rem; }
  p { font-size: 1.05rem; }
  div { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: .6rem; }
  @keyframes rise { from { opacity: 0; transform: translateY(16px) scale(.97); } }
  @keyframes show { from { opacity: 0; } }
</style>
