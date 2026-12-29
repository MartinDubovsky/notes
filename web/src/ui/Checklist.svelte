<script lang="ts">
  import { tick } from 'svelte'
  import { flip } from 'svelte/animate'
  import { slide } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { newId } from '../lib/id'
  import { t } from '../lib/i18n.svelte'
  import type { Item, LocalNote } from '../lib/types'
  import { moveItem, toggleItem } from '../lib/util'
  import { autosize } from './autosize'
  import Icon from './Icon.svelte'

  let { note, readonly }: { note: LocalNote; readonly: boolean } = $props()
  let root: HTMLElement
  let showDone = $state(true)
  let dragging = $state('')
  let offset = $state(0)

  const open = $derived(note.items.filter((i) => !i.checked))
  const done = $derived(note.items.filter((i) => i.checked))
  const save = (items: Item[]) => app.edit(note.id, { items })
  const change = (id: string, patch: Partial<Item>) => save(note.items.map((i) => (i.id === id ? { ...i, ...patch } : i)))

  async function focus(id: string, at?: number) {
    await tick()
    const el = root.querySelector<HTMLTextAreaElement>(`[data-item="${id}"] textarea`)
    el?.focus()
    if (el) el.selectionStart = el.selectionEnd = at ?? el.value.length
  }

  function add(after: string | null, texts: string[] = [''], indent = 0) {
    const fresh = texts.slice(0, 2000 - note.items.length).map((text): Item => ({ id: newId(), text, checked: false, indent }))
    if (!fresh.length) return
    const at = after === null ? note.items.length : note.items.findIndex((i) => i.id === after) + 1
    save([...note.items.slice(0, at), ...fresh, ...note.items.slice(at)])
    void focus(fresh.at(-1)!.id)
  }

  function remove(id: string) {
    const i = open.findIndex((x) => x.id === id)
    save(note.items.filter((x) => x.id !== id))
    const next = open[i - 1] ?? open[i + 1]
    if (next) void focus(next.id)
  }

  function key(e: KeyboardEvent & { currentTarget: HTMLTextAreaElement }, item: Item) {
    const el = e.currentTarget
    if (e.isComposing) return
    if (e.key === 'Enter' && !e.ctrlKey && !e.metaKey) {
      e.preventDefault()
      const [before, after] = [item.text.slice(0, el.selectionStart), item.text.slice(el.selectionEnd)]
      const fresh: Item = { id: newId(), text: after, checked: false, indent: item.indent }
      const at = note.items.findIndex((i) => i.id === item.id)
      save([...note.items.slice(0, at), { ...item, text: before }, fresh, ...note.items.slice(at + 1)])
      void focus(fresh.id, 0)
    } else if (e.key === 'Backspace' && el.selectionStart === 0 && el.selectionEnd === 0) {
      const i = open.findIndex((x) => x.id === item.id)
      const prev = open[i - 1]
      if (item.indent) change(item.id, { indent: 0 })
      else if (prev) {
        e.preventDefault()
        save(note.items.filter((x) => x.id !== item.id).map((x) => (x.id === prev.id ? { ...x, text: x.text + item.text } : x)))
        void focus(prev.id, prev.text.length)
      }
    } else if ((e.key === ']' || e.key === '[') && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (open[0]?.id !== item.id) change(item.id, { indent: e.key === ']' ? 1 : 0 })
    } else if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      e.preventDefault()
      const i = open.findIndex((x) => x.id === item.id)
      const before = e.key === 'ArrowUp' ? open[i - 1]?.id : (open[i + 2]?.id ?? null)
      if (before !== undefined && i + (e.key === 'ArrowDown' ? 1 : 0) < open.length) save(moveItem(note.items, item.id, before))
      void focus(item.id, el.selectionStart)
    } else if (e.key === 'ArrowUp' && el.selectionStart === 0) {
      const prev = open[open.findIndex((x) => x.id === item.id) - 1]
      if (prev) (e.preventDefault(), void focus(prev.id))
    } else if (e.key === 'ArrowDown' && el.selectionEnd === el.value.length) {
      const next = open[open.findIndex((x) => x.id === item.id) + 1]
      if (next) (e.preventDefault(), void focus(next.id))
    }
  }

  function paste(e: ClipboardEvent & { currentTarget: HTMLTextAreaElement }, item: Item) {
    const lines = (e.clipboardData?.getData('text/plain') ?? '').split(/\r?\n/).map((l) => l.replace(/^\s*(?:[-*•]\s+)?(?:\[[ xX]\]\s*)?/, '')).filter((l) => l.trim())
    if (lines.length < 2) return
    e.preventDefault()
    const el = e.currentTarget
    const first = item.text.slice(0, el.selectionStart) + lines[0] + item.text.slice(el.selectionEnd)
    const at = note.items.findIndex((i) => i.id === item.id)
    const fresh = lines.slice(1, 2000).map((text): Item => ({ id: newId(), text, checked: false, indent: item.indent }))
    save([...note.items.slice(0, at), { ...item, text: first }, ...fresh, ...note.items.slice(at + 1)].slice(0, 2000))
    void focus(fresh.at(-1)!.id)
  }

  function grab(e: PointerEvent & { currentTarget: HTMLElement }, item: Item) {
    if (e.button !== 0) return
    e.preventDefault()
    const handle = e.currentTarget
    const row = () => root.querySelector<HTMLElement>(`[data-item="${item.id}"]`)!
    handle.setPointerCapture(e.pointerId)
    dragging = item.id
    const lift = e.clientY - row().getBoundingClientRect().top
    let last = 0
    const place = (y: number) => {
      offset = 0
      const el = row()
      el.style.translate = 'none'
      offset = y - lift - el.getBoundingClientRect().top
      el.style.translate = `0 ${offset}px`
    }
    const move = (m: PointerEvent) => {
      place(m.clientY)
      if (m.timeStamp - last < 140) return
      const rows = [...root.querySelectorAll<HTMLElement>('.open > [data-item]')]
      const from = rows.findIndex((r) => r.dataset.item === item.id)
      const over = rows.findIndex((r) => {
        const b = r.getBoundingClientRect()
        return r.dataset.item !== item.id && m.clientY > b.top && m.clientY < b.bottom
      })
      if (over < 0) return
      const before = over < from ? rows[over]!.dataset.item! : (rows[over + 1]?.dataset.item ?? null)
      save(moveItem(note.items, item.id, before))
      last = m.timeStamp
      void tick().then(() => dragging && place(m.clientY))
    }
    const drop = () => {
      handle.removeEventListener('pointermove', move)
      row().style.translate = ''
      dragging = ''
    }
    handle.addEventListener('pointermove', move)
    handle.addEventListener('lostpointercapture', drop, { once: true })
  }
</script>

{#snippet line(item: Item)}
  {#if !readonly && !item.checked}
    <span class="grip" role="presentation" title={t('moveItem')} onpointerdown={(e) => grab(e, item)}><Icon name="grip" size={18} /></span>
  {:else}<span class="grip off"></span>{/if}
  <button type="button" class="box" role="checkbox" aria-checked={item.checked} aria-label={item.text || t('item')} disabled={readonly} onclick={() => save(toggleItem(note.items, item.id))}>
    <svg viewBox="0 0 18 18" width="18" height="18" aria-hidden="true"><path d="M4 9.500l3.300 3.300L14 5.800" pathLength="1" /></svg>
  </button>
  <textarea rows="1" value={item.text} {readonly} aria-label={t('item')} placeholder={t('item')} maxlength="10000" enterkeyhint="next" {@attach autosize(item.text)}
    oninput={(e) => change(item.id, { text: e.currentTarget.value.replace(/\n/g, ' ') })} onkeydown={(e) => key(e, item)} onpaste={(e) => paste(e, item)}></textarea>
  {#if !readonly}<button type="button" class="icon-btn x" aria-label={t('removeItem')} onclick={() => remove(item.id)}><Icon name="close" size={18} /></button>{/if}
{/snippet}

<div bind:this={root}>
  <ul class="open">
    {#each open as item (item.id)}
      <li data-item={item.id} class={{ indent: item.indent === 1, dragging: dragging === item.id }} animate:flip={{ duration: dragging === item.id ? 0 : 220 }} in:slide={{ duration: 160 }}>{@render line(item)}</li>
    {/each}
  </ul>
  {#if !readonly}
    <button type="button" class="add" onclick={() => add(open.at(-1)?.id ?? null)}><Icon name="plus" size={20} />{t('addItem')}</button>
  {/if}
  {#if done.length}
    <button type="button" class="done" aria-expanded={showDone} onclick={() => (showDone = !showDone)}><span class={{ closed: !showDone }}><Icon name="chevron" size={20} /></span>{t('completed', { n: done.length })}</button>
    {#if showDone}
      <ul transition:slide={{ duration: 220 }}>
        {#each done as item (item.id)}
          <li class={['checked', { indent: item.indent === 1 }]} animate:flip={{ duration: 220 }} in:slide={{ duration: 160 }}>{@render line(item)}</li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<style>
  li { display: flex; align-items: flex-start; gap: .35rem; padding: .28rem 0; transition: padding .18s; }
  .indent { padding-left: 1.7rem; }
  .dragging { position: relative; z-index: 2; background: var(--fill); border-radius: 10px; box-shadow: var(--shadow-2); }
  .grip { flex: none; width: 24px; height: 28px; margin-left: -8px; display: grid; place-items: center; color: var(--muted); cursor: grab; touch-action: none; opacity: .75; }
  .off { visibility: hidden; }
  .box { position: relative; flex: none; width: 21px; height: 21px; margin: 3px .35rem 0 0; border: 1.7px solid var(--muted); border-radius: 6px; display: grid; place-items: center; transition: background-color .18s, border-color .18s; }
  .box::after { content: ''; position: absolute; inset: -11px; }
  .box path { fill: none; stroke: var(--fill); stroke-width: 2.4; stroke-linecap: round; stroke-linejoin: round; stroke-dasharray: 1; stroke-dashoffset: 1; transition: stroke-dashoffset .22s .04s; }
  .box[aria-checked='true'] { background: var(--muted); border-color: var(--muted); }
  .box[aria-checked='true'] path { stroke-dashoffset: 0; }
  textarea { flex: 1; min-width: 0; padding: 1px 0; overflow: hidden; }
  .checked textarea { color: var(--muted); text-decoration: line-through; }
  .x { width: 28px; height: 28px; color: var(--muted); }
  @media (hover: hover) { .x { opacity: 0; } li:hover .x, li:focus-within .x { opacity: 1; } }
  .add, .done { display: flex; align-items: center; gap: .6rem; min-height: 42px; color: var(--muted); padding-left: 14px; }
  .done { font-weight: 600; font-size: .92rem; width: 100%; border-top: 1px solid var(--hover); margin-top: .3rem; }
  .done span { display: grid; transition: rotate .2s; }
  .closed { rotate: -90deg; }
</style>
