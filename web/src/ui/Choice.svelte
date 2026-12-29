<script lang="ts" generics="T extends string">
  let { options, value, label, onpick }: { options: { value: T; text: string }[]; value: T; label: string; onpick: (v: T) => void } = $props()
</script>

<div role="radiogroup" aria-label={label}>
  {#each options as o (o.value)}
    <button type="button" role="radio" aria-checked={value === o.value} onclick={() => onpick(o.value)}>{o.text}</button>
  {/each}
</div>

<style>
  div { display: inline-flex; flex-wrap: wrap; gap: .2rem; padding: .25rem; border-radius: 14px; background: var(--sunken); }
  button { min-height: 38px; padding: 0 1rem; border-radius: 11px; font-weight: 550; transition: background-color .2s; }
  button[aria-checked='true'] { background: var(--surface); box-shadow: var(--shadow-1); }
</style>
