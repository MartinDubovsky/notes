<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'

  let { value = $bindable(), label, hint, fresh = false, focus = false }: { value: string; label: string; hint?: string; fresh?: boolean; focus?: boolean } = $props()
  let shown = $state(false)
  let input: HTMLInputElement
  $effect(() => {
    if (focus) input.focus()
  })
</script>

<label class="field">
  <span>{label}</span>
  <span class="wrap">
    <input class="input" bind:this={input} bind:value type={shown ? 'text' : 'password'} required maxlength="256"
      autocomplete={fresh ? 'new-password' : 'current-password'} autocapitalize="off" spellcheck="false" />
    <button type="button" class="icon-btn" aria-label={shown ? t('hidePassword') : t('showPassword')} onclick={() => (shown = !shown)}>
      <Icon name={shown ? 'eyeoff' : 'eye'} />
    </button>
  </span>
  {#if hint}<small>{hint}</small>{/if}
</label>

<style>
  .wrap { position: relative; display: block; }
  .input { padding-right: 3.2rem; }
  .icon-btn { position: absolute; right: 3px; top: 3px; color: var(--muted); }
</style>
