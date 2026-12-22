<script lang="ts">
  import { fade } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import Auth from './Auth.svelte'
  import Question from './Question.svelte'
  import Shell from './Shell.svelte'
  import Toasts from './Toasts.svelte'

  let slow = $state(false)
  setTimeout(() => (slow = true), 500)
</script>

{#if app.phase === 'ready'}
  <Shell />
{:else if app.phase === 'loading'}
  {#if slow}<div class="wait" in:fade><img src="/icon.svg" alt="" width="72" height="72" /></div>{/if}
{:else if app.phase === 'unreachable' || app.phase === 'storage'}
  <main class="wait">
    <img src="/icon.svg" alt="" width="72" height="72" />
    <h1>{app.phase === 'storage' ? t('err_internal') : t('loadFailed')}</h1>
    <p>{app.phase === 'storage' ? t('err_storage') : t('loadFailedHint')}</p>
    <button class="btn primary" onclick={() => location.reload()}>{t('retry')}</button>
  </main>
{:else}
  <Auth />
{/if}
<Question />
<Toasts />

<style>
  .wait { min-height: 100dvh; display: grid; place-content: center; justify-items: center; gap: 1rem; padding: 1.5rem; text-align: center; }
  p { color: var(--muted); }
</style>
