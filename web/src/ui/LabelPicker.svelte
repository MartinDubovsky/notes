<script lang="ts">
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import type { LocalNote } from '../lib/types'
  import { fold } from '../lib/util'
  import Icon from './Icon.svelte'

  let { note }: { note: LocalNote } = $props()
  let query = $state('')
  const found = $derived(app.labels.filter((l) => fold(l.name).includes(fold(query.trim()))))
  const exact = $derived(app.labels.some((l) => fold(l.name) === fold(query.trim())))

  function toggle(id: string) {
    const has = note.labels.includes(id)
    app.edit(note.id, { labels: has ? note.labels.filter((x) => x !== id) : [...note.labels, id] })
  }
  function create() {
    const l = app.putLabel(query)
    if (l && !note.labels.includes(l.id)) toggle(l.id)
    query = ''
  }
</script>

<form onsubmit={(e) => (e.preventDefault(), exact ? found[0] && toggle(found[0].id) : create())}>
  <input class="input" bind:value={query} placeholder={t('labelNew')} aria-label={t('labelNew')} maxlength="100" />
  <ul>
    {#each found as l (l.id)}
      {const on = $derived(note.labels.includes(l.id))}
      <li><button type="button" role="checkbox" aria-checked={on} onclick={() => toggle(l.id)}><span class={['box', { on }]}>{#if on}<Icon name="check" size={15} />{/if}</span>{l.name}</button></li>
    {/each}
    {#if query.trim() && !exact}
      <li><button><Icon name="plus" size={18} />{t('labelCreate', { name: query.trim() })}</button></li>
    {/if}
  </ul>
</form>

<style>
  form { width: 250px; }
  ul { margin-top: .4rem; }
  li button { display: flex; align-items: center; gap: .7rem; width: 100%; min-height: 42px; padding: .4rem .6rem; border-radius: 10px; text-align: left; overflow-wrap: anywhere; }
  li button:hover { background: var(--hover); }
  .box { flex: none; width: 20px; height: 20px; border: 1.7px solid var(--muted); border-radius: 6px; display: grid; place-items: center; }
  .on { background: var(--accent); border-color: var(--accent); color: var(--accent-ink); }
</style>
