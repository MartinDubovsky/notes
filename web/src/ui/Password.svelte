<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'

  let { value = $bindable(), label, hint, fresh = false, focus = false }: { value: string; label: string; hint?: string; fresh?: boolean; focus?: boolean } = $props()
  const id = $props.id()
  let shown = $state(false)
  let input: HTMLInputElement
  $effect(() => {
    if (focus) input.focus()
  })
</script>

<div class="field">
  <label for={id}>{label}</label>
  <span class="wrap">
    <input class="input" {id} bind:this={input} bind:value type={shown ? 'text' : 'password'} required maxlength="256" aria-describedby={hint ? `${id}-hint` : undefined}
      autocomplete={fresh ? 'new-password' : 'current-password'} autocapitalize="off" spellcheck="false" />
    <button type="button" class="icon-btn" aria-label={shown ? t('hidePassword') : t('showPassword')} onclick={() => (shown = !shown)}>
      <Icon name={shown ? 'eyeoff' : 'eye'} />
    </button>
  </span>
  {#if hint}<small id="{id}-hint">{hint}</small>{/if}
</div>

<style>
  .wrap { position: relative; display: block; }
  .input { padding-right: 3.2rem; }
  .icon-btn { position: absolute; right: 3px; top: 3px; color: var(--muted); }
</style>
