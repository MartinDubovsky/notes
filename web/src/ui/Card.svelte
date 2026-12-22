<script lang="ts">
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import type { LocalNote } from '../lib/types'
  import AudioPlayer from './AudioPlayer.svelte'
  import ColorPicker from './ColorPicker.svelte'
  import Icon from './Icon.svelte'
  import LabelPicker from './LabelPicker.svelte'
  import Links from './Links.svelte'
  import Menu from './Menu.svelte'

  let { note }: { note: LocalNote } = $props()
  const files = $derived(app.files(note))
  const images = $derived(files.filter((f) => f.kind === 'image'))
  const sounds = $derived(files.filter((f) => f.kind === 'audio'))
  const others = $derived(files.filter((f) => f.kind === 'file' || f.kind === 'video'))
  const labels = $derived(app.noteLabels(note))
  const todo = $derived(note.items.filter((i) => !i.checked && i.text))
  const done = $derived(note.items.filter((i) => i.checked).length)
  const name = $derived(note.title || note.body.slice(0, 80) || todo[0]?.text || files[0]?.name || t('newNote'))
  const open = $derived(app.route.note === note.id)

  function key(e: KeyboardEvent) {
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'e' && !note.trashedAt) app.archive(note)
    else if (e.key === 'f' && !note.trashedAt) app.pin(note)
    else if (e.key === '#' || e.key === 'Delete') app.trash(note)
    else return
    e.preventDefault()
    e.stopPropagation()
  }
</script>

<article class={['card', { pinned: note.pinned, away: open }]} data-color={note.color} style:--fill="var(--c-{note.color})"
  style:view-transition-name={app.morph === note.id && !open ? 'note' : 'none'}>
  <button class="cover" aria-label={name} onclick={() => app.openNote(note.id)} onkeydown={key}></button>
  {#if images.length}
    <div class="images" data-n={Math.min(images.length, 4)}>
      {#each images.slice(0, 4) as f (f.id)}
        <img src={f.thumb} alt="" loading="lazy" decoding="async" draggable="false"
          style:aspect-ratio={images.length === 1 && f.width ? Math.max(0.7, f.width / f.height) : null} />
      {/each}
      {#if images.length > 4}<span class="count">+{images.length - 4}</span>{/if}
    </div>
  {/if}
  <div class="content">
    {#if note.title}<h3>{note.title}</h3>{/if}
    {#if note.body}<p class="body"><Links text={note.body.slice(0, 900)} /></p>{/if}
    {#if note.kind === 'list'}
      <ul>
        {#each todo.slice(0, 8) as i (i.id)}
          <li class={{ indent: i.indent }}>
            <button class="box" role="checkbox" aria-checked="false" aria-label={i.text} data-nodrag disabled={note.trashedAt > 0}
              onclick={() => app.edit(note.id, { items: note.items.map((x) => (x.id === i.id ? { ...x, checked: true } : x)) })}></button>
            <span><Links text={i.text} /></span>
          </li>
        {/each}
      </ul>
      {#if todo.length > 8}<p class="hint">{t('moreItems', { n: todo.length - 8 })}</p>{/if}
      {#if done}<p class="hint">{t('completed', { n: done })}</p>{/if}
    {/if}
    {#each sounds.slice(0, 2) as f (f.id)}<div class="above"><AudioPlayer file={f} compact /></div>{/each}
    {#if others.length || labels.length || note.failed}
      <div class="chips">
        {#each others.slice(0, 3) as f (f.id)}<span class="chip file"><Icon name="file" size={15} />{f.name}</span>{/each}
        {#if others.length > 3}<span class="chip">+{others.length - 3}</span>{/if}
        {#each labels.slice(0, 4) as l (l)}<span class="chip">{l}</span>{/each}
        {#if labels.length > 4}<span class="chip">+{labels.length - 4}</span>{/if}
        {#if note.failed}<span class="chip failed" title={t('noteFailed')}><Icon name="warn" size={15} />{t('syncError')}</span>{/if}
      </div>
    {/if}
    {#if !note.title && !note.body && !todo.length && !done && !files.length}<p class="hint">…</p>{/if}
  </div>
  {#if !note.trashedAt}
    <button class="fold" aria-label={note.pinned ? t('unpin') : t('pin')} title={note.pinned ? t('unpin') : t('pin')} aria-pressed={note.pinned} data-nodrag onclick={() => app.pin(note)}>
      <span class="hold"><Icon name="pin" size={17} /></span>
    </button>
    <div class="tools" data-nodrag>
      <Menu icon="palette" label={t('color')}>{#snippet children()}<ColorPicker value={note.color} onpick={(color) => app.edit(note.id, { color })} />{/snippet}</Menu>
      <Menu icon="label" label={t('labels')}>{#snippet children()}<LabelPicker {note} />{/snippet}</Menu>
      <button class="icon-btn" aria-label={t(note.archived ? 'fromArchive' : 'toArchive')} title={t(note.archived ? 'fromArchive' : 'toArchive')} onclick={() => app.archive(note)}><Icon name={note.archived ? 'unarchive' : 'archive'} /></button>
      <button class="icon-btn" aria-label={t('toTrash')} title={t('toTrash')} onclick={() => app.trash(note)}><Icon name="trash" /></button>
    </div>
  {:else}
    <div class="tools" data-nodrag>
      <button class="icon-btn" aria-label={t('restore')} title={t('restore')} onclick={() => app.trash(note)}><Icon name="restore" /></button>
      <button class="icon-btn" aria-label={t('deleteForever')} title={t('deleteForever')} onclick={() => app.deleteForever(note)}><Icon name="trash" /></button>
    </div>
  {/if}
</article>

<style>
  .card {
    --fold: 0px; position: relative; background: var(--fill); border-radius: var(--radius); overflow: hidden; user-select: none; -webkit-user-select: none; -webkit-touch-callout: none;
    clip-path: polygon(-30px -30px, calc(100% - var(--fold)) -30px, calc(100% - var(--fold)) 0, 100% var(--fold), calc(100% + 30px) var(--fold), calc(100% + 30px) calc(100% + 30px), -30px calc(100% + 30px)); transition: --fold .32s var(--ease), background-color .25s;
  }
  .pinned { --fold: 26px; }
  .away { visibility: hidden; }
  .cover { position: absolute; inset: 0; z-index: 1; border-radius: inherit; }
  .cover:focus-visible { outline-offset: -4px; }
  .content { padding: .85rem 1rem .9rem; display: grid; gap: .5rem; }
  h3 { font-size: 1.08rem; font-weight: 650; padding-right: 1.4rem; overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 4; line-clamp: 4; overflow: hidden; }
  .body { white-space: pre-wrap; overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 12; line-clamp: 12; overflow: hidden; }
  .body:first-child { padding-right: 1.2rem; }
  li { display: flex; gap: .55rem; align-items: flex-start; padding: .14rem 0; overflow-wrap: anywhere; }
  li span { min-width: 0; }
  .indent { padding-left: 1.3rem; }
  .box { position: relative; z-index: 2; flex: none; width: 17px; height: 17px; margin-top: .22rem; border: 1.7px solid var(--muted); border-radius: 5px; transition: background-color .15s, border-color .15s; }
  .box::after { content: ''; position: absolute; inset: -9px; }
  .box:hover:not(:disabled) { border-color: var(--accent); background: var(--accent-soft); }
  .images { display: grid; gap: 2px; position: relative; }
  .images img { width: 100%; height: 100%; min-height: 60px; object-fit: cover; display: block; background: var(--hover); }
  .images:not([data-n='1']) { grid-template-columns: 1fr 1fr; }
  .images:not([data-n='1']) img { aspect-ratio: 1; }
  .images[data-n='3'] img:first-child { grid-column: 1 / -1; aspect-ratio: 2; }
  .count { position: absolute; right: 8px; bottom: 8px; padding: .1rem .55rem; border-radius: 99px; background: rgb(0 0 0 / .62); color: #fff; font-size: .85rem; font-weight: 600; }
  .above { position: relative; z-index: 2; display: flex; }
  .chips { display: flex; flex-wrap: wrap; gap: .35rem; }
  .chip { display: inline-flex; align-items: center; gap: .3rem; max-width: 100%; padding: .12rem .6rem; border-radius: 7px; background: var(--hover); font-size: .84rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .failed { color: var(--accent); }
  /* A pinned note has its corner folded down. */
  .fold { position: absolute; z-index: 3; top: 0; right: 0; width: 44px; height: 44px; }
  .fold::before {
    content: ''; position: absolute; top: 0; right: 0; width: var(--fold); height: var(--fold); border-bottom-left-radius: 7px;
    background: var(--accent); clip-path: polygon(0 0, 100% 100%, 0 100%); transition: transform .2s;
  }
  .hold { position: absolute; top: 8px; right: 8px; display: grid; width: 28px; height: 28px; place-items: center; border-radius: 50%; opacity: 0; transition: opacity .15s, background-color .15s; }
  .tools { position: absolute; z-index: 3; inset: auto 0 0; display: flex; justify-content: flex-end; gap: 0; padding: 1.6rem .3rem .2rem; opacity: 0; pointer-events: none; transition: opacity .16s; background: linear-gradient(transparent, var(--fill) 45%); }
  .tools :global(.icon-btn) { width: 36px; height: 36px; pointer-events: auto; }
  @media (hover: hover) {
    .card:hover .tools, .card:focus-within .tools { opacity: 1; }
    .card:not(.pinned):hover .hold, .fold:focus-visible .hold { opacity: 1; background: var(--fill); }
    .card:not(.pinned) .fold:hover .hold { background: var(--accent); color: var(--accent-ink); }
  }
  @media (hover: none) {
    .tools { display: none; }
    .card:not(.pinned) .fold { display: none; }
  }
  @media (max-width: 719px) {
    .content { padding: .7rem .8rem .75rem; font-size: .95rem; }
    h3 { font-size: 1rem; }
  }
</style>
