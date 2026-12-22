<script lang="ts">
  import { COLORS, type Color } from '../lib/types'
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'

  let { value, onpick }: { value: Color; onpick: (c: Color) => void } = $props()
</script>

<div class="colors">
  {#each COLORS as c (c)}
    <button type="button" aria-label={t(`colorOf_${c}`)} title={t(`colorOf_${c}`)} aria-pressed={value === c} style:background="var(--c-{c})" onclick={() => onpick(c)}>
      {#if value === c}<Icon name="check" size={18} />{/if}
    </button>
  {/each}
</div>

<style>
  .colors { display: grid; grid-template-columns: repeat(6, 38px); gap: 8px; padding: 4px; }
  button { height: 38px; border-radius: 50%; border: 1.5px solid var(--line); display: grid; place-items: center; transition: transform .18s var(--ease); }
  button[aria-pressed='true'] { border-color: var(--ink); }
  @media (hover: hover) { button:hover { transform: scale(1.12); } }
</style>
