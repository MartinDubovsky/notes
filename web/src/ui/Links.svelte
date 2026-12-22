<script lang="ts">
  import { linkify } from '../lib/util'
  let { text }: { text: string } = $props()
</script>

{#each linkify(text) as p, i (i)}{#if p.href}<a href={p.href} target="_blank" rel="noopener noreferrer nofollow" data-nodrag>{p.text}</a>{:else}{p.text}{/if}{/each}

<style>
  a { color: inherit; text-decoration-color: var(--accent); text-underline-offset: 2px; overflow-wrap: anywhere; position: relative; z-index: 2; }
</style>
