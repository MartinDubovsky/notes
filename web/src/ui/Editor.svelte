<script lang="ts">
  import { untrack } from 'svelte'
  import { scale } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t, when } from '../lib/i18n.svelte'
  import { autosize } from './autosize'
  import Checklist from './Checklist.svelte'
  import ColorPicker from './ColorPicker.svelte'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'
  import LabelPicker from './LabelPicker.svelte'
  import Lightbox from './Lightbox.svelte'
  import Links from './Links.svelte'
  import Menu from './Menu.svelte'
  import Recorder from './Recorder.svelte'

  const note = $derived(app.open)
  const files = $derived(note ? app.files(note) : [])
  const images = $derived(files.filter((f) => f.kind === 'image'))
  const readonly = $derived((note?.trashedAt ?? 0) > 0)
  const labels = $derived(note?.labels.map((id) => ({ id, name: app.labelNames.get(id) })).filter((l) => l.name) ?? [])
  const links = $derived(/https?:\/\//i.test(note?.body ?? ''))

  let dialog: HTMLDialogElement
  let imageInput = $state<HTMLInputElement>()
  let fileInput = $state<HTMLInputElement>()
  let recording = $state(app.recordFor !== '')
  let viewing = $state(-1)

  function show(el: HTMLDialogElement) {
    el.showModal()
    const fresh = note && !note.title && !note.body && !note.items.some((i) => i.text) && !files.length
    if (fresh && !recording) el.querySelector<HTMLTextAreaElement>(note.kind === 'list' ? 'li textarea' : '.text')?.focus()
    else el.focus()
  }

  function pick(e: Event & { currentTarget: HTMLInputElement }) {
    if (note) app.attach(note.id, e.currentTarget.files ?? [])
    e.currentTarget.value = ''
  }
  function paste(e: ClipboardEvent) {
    const f = [...(e.clipboardData?.files ?? [])]
    if (!note || readonly || !f.length) return
    e.preventDefault()
    app.attach(note.id, f)
  }
  function key(e: KeyboardEvent) {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) app.closeNote()
  }
  async function drop(act: () => unknown) {
    if ((await act()) !== false) app.closeNote()
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dialog} {@attach (el) => untrack(() => show(el))} tabindex="-1" aria-label={note?.title || t('body')} style:--fill="var(--c-{note?.color ?? 'default'})" style:view-transition-name={app.morph ? 'note' : 'none'}
  oncancel={(e) => (e.preventDefault(), e.target === dialog && app.closeNote())} onclick={(e) => e.target === dialog && app.closeNote()} onpaste={paste} onkeydown={key}>
  {#if note}
    <div class="sheet">
      <header>
        <button type="button" class="icon-btn" aria-label={t('close')} title={t('close')} onclick={() => app.closeNote()}><Icon name="back" /></button>
        <span class="state">{t('edited', { when: when(note.updatedAt) })}</span>
        {#if readonly}
          <button type="button" class="icon-btn" aria-label={t('restore')} title={t('restore')} onclick={() => drop(() => app.trash(note))}><Icon name="restore" /></button>
          <button type="button" class="icon-btn" aria-label={t('deleteForever')} title={t('deleteForever')} onclick={() => drop(() => app.deleteForever(note))}><Icon name="trash" /></button>
        {:else}
          <button type="button" class={['icon-btn', { on: note.pinned }]} aria-pressed={note.pinned} aria-label={t(note.pinned ? 'unpin' : 'pin')} title={t(note.pinned ? 'unpin' : 'pin')} onclick={() => app.pin(note)}><Icon name="pin" /></button>
          <button type="button" class="icon-btn" aria-label={t(note.archived ? 'fromArchive' : 'toArchive')} title={t(note.archived ? 'fromArchive' : 'toArchive')} onclick={() => drop(() => app.archive(note))}><Icon name={note.archived ? 'unarchive' : 'archive'} /></button>
          <button type="button" class="icon-btn" aria-label={t('toTrash')} title={t('toTrash')} onclick={() => drop(() => app.trash(note))}><Icon name="trash" /></button>
        {/if}
      </header>
      <div class="scroll">
        {#if images.length}
          <div class="images" data-n={Math.min(images.length, 3)}>
            {#each images as f, i (f.id)}
              <button type="button" in:scale={{ start: 0.92, duration: 220 }} aria-label="{t('open')}: {f.name}" onclick={() => (viewing = i)}>
                <img src={images.length === 1 ? f.src : f.thumb} alt={f.name} style:aspect-ratio={images.length === 1 && f.width ? f.width / f.height : null} />
                {#if f.pending}<span class="wait">{#if f.error}<Icon name="warn" size={16} />{:else}{Math.round((app.progress[f.id] ?? 0) * 100)} %{/if}</span>{/if}
              </button>
            {/each}
          </div>
        {/if}
        <div class="page">
          {#if readonly}<p class="note">{t('inTrash')}</p>{/if}
          {#if note.failed}<p class="note">{t('noteFailed')}</p>{/if}
          <textarea class="title" rows="1" value={note.title} {readonly} placeholder={readonly ? '' : t('title')} aria-label={t('title')} maxlength="1000" enterkeyhint="next" {@attach autosize(note.title)}
            oninput={(e) => app.edit(note.id, { title: e.currentTarget.value.replace(/\n/g, ' ') })}
            onkeydown={(e) => e.key === 'Enter' && !e.isComposing && !e.ctrlKey && !e.metaKey && (e.preventDefault(), dialog.querySelector<HTMLTextAreaElement>('.text, li textarea')?.focus())}></textarea>
          {#if note.kind === 'text' || note.body}
            <textarea class="text" rows="1" value={note.body} {readonly} placeholder={readonly ? '' : t('compose')} aria-label={t('body')} maxlength="200000" {@attach autosize(note.body)}
              oninput={(e) => app.edit(note.id, { body: e.currentTarget.value })}></textarea>
          {/if}
          {#if links}
            <p class="links">{#each note.body.match(/https?:\/\/[^\s<>"]+/gi)?.slice(0, 12) ?? [] as l, i (i)}<span><Icon name="link" size={16} /><Links text={l} /></span>{/each}</p>
          {/if}
          {#if note.kind === 'list'}<Checklist {note} {readonly} />{/if}
          <Files files={files.filter((f) => f.kind !== 'image')} {readonly} />
          {#if labels.length}
            <div class="chips">
              {#each labels as l (l.id)}
                <span class="chip" transition:scale={{ duration: 160, start: 0.8 }}>{l.name}{#if !readonly}<button type="button" aria-label="{t('delete')}: {l.name}" onclick={() => app.edit(note.id, { labels: note.labels.filter((x) => x !== l.id) })}><Icon name="close" size={14} /></button>{/if}</span>
              {/each}
            </div>
          {/if}
        </div>
      </div>
      {#if recording}<Recorder noteId={note.id} onend={() => ((recording = false), (app.recordFor = ''))} />{/if}
      {#if !readonly}
        <footer>
          <Menu icon="palette" label={t('color')}>{#snippet children()}<ColorPicker value={note.color} onpick={(color) => app.edit(note.id, { color })} />{/snippet}</Menu>
          <Menu icon="label" label={t('labels')}>{#snippet children()}<LabelPicker {note} />{/snippet}</Menu>
          <button type="button" class="icon-btn" aria-label={t('addImage')} title={t('addImage')} onclick={() => imageInput?.click()}><Icon name="image" /></button>
          <button type="button" class="icon-btn" aria-label={t('record')} title={t('record')} disabled={recording} onclick={() => (recording = true)}><Icon name="mic" /></button>
          <button type="button" class="icon-btn" aria-label={t('addFile')} title={t('addFile')} onclick={() => fileInput?.click()}><Icon name="clip" /></button>
          <button type="button" class="icon-btn" aria-label={t(note.kind === 'list' ? 'toText' : 'toList')} title={t(note.kind === 'list' ? 'toText' : 'toList')} onclick={() => app.convert(note)}><Icon name={note.kind === 'list' ? 'text' : 'list'} /></button>
          <Menu icon="more" label={t('more')}>
            {#snippet children(close)}
              <div class="menu">
                <button type="button" onclick={() => { close(); if (app.duplicate(note)) app.closeNote() }}><Icon name="copy" size={20} />{t('duplicate')}</button>
                {#if note.items.some((i) => i.checked)}
                  <button type="button" onclick={() => (close(), app.edit(note.id, { items: note.items.map((i) => ({ ...i, checked: false })) }))}><Icon name="restore" size={20} />{t('uncheckAll')}</button>
                  <button type="button" onclick={() => (close(), app.edit(note.id, { items: note.items.filter((i) => !i.checked) }))}><Icon name="trash" size={20} />{t('deleteChecked')}</button>
                {/if}
              </div>
            {/snippet}
          </Menu>
          <button type="button" class="btn end" onclick={() => app.closeNote()}>{t('done')}</button>
          <input bind:this={imageInput} type="file" accept="image/*" multiple hidden onchange={pick} />
          <input bind:this={fileInput} type="file" multiple hidden onchange={pick} />
        </footer>
      {/if}
    </div>
    <Lightbox {images} bind:index={viewing} {readonly} />
  {/if}
</dialog>

<style>
  dialog { margin: 7vh auto auto; width: min(660px, calc(100vw - 2.5rem)); max-height: 84vh; border-radius: 16px; background: var(--fill); box-shadow: var(--shadow-3); overflow: hidden; outline: none; transition: background-color .25s; }
  dialog[open] { display: flex; }
  dialog::backdrop { background: var(--scrim); }
  .sheet { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  header, footer { display: flex; align-items: center; gap: .1rem; padding: .4rem .5rem; flex: none; }
  .state { flex: 1; color: var(--muted); font-size: .88rem; padding-left: .3rem; }
  .on { color: var(--accent-ink); background: var(--accent); }
  .scroll { flex: 1; overflow-y: auto; overscroll-behavior: contain; min-height: 0; }
  .page { padding: .5rem 1.25rem 1.25rem; display: grid; gap: .9rem; }
  .title { font: 650 1.45rem/1.25 var(--display); }
  .text { min-height: 5rem; line-height: 1.6; overflow: hidden; }
  .images { display: grid; gap: 3px; grid-template-columns: repeat(3, 1fr); }
  .images[data-n='1'] { grid-template-columns: 1fr; }
  .images[data-n='2'] { grid-template-columns: 1fr 1fr; }
  .images button { position: relative; display: block; overflow: hidden; }
  .images img { width: 100%; height: 100%; aspect-ratio: 1; object-fit: cover; display: block; }
  .images[data-n='1'] img { max-height: 52vh; object-fit: contain; aspect-ratio: auto; background: var(--hover); }
  .wait { position: absolute; left: 8px; bottom: 8px; padding: .15rem .6rem; border-radius: 99px; background: rgb(0 0 0 / .65); color: #fff; font-size: .82rem; font-variant-numeric: tabular-nums; }
  .note { background: var(--warn-bg); color: var(--warn-ink); padding: .6rem .8rem; border-radius: 10px; font-size: .93rem; }
  .links { display: grid; gap: .35rem; font-size: .92rem; }
  .links span { display: flex; gap: .5rem; align-items: center; min-width: 0; }
  .chips { display: flex; flex-wrap: wrap; gap: .4rem; }
  .chip { display: inline-flex; align-items: center; gap: .2rem; min-height: 30px; padding: 0 .7rem; border-radius: 9px; background: var(--hover); font-size: .9rem; }
  .chip button { display: grid; place-items: center; width: 26px; height: 26px; margin-right: -.45rem; border-radius: 50%; }
  .chip button:hover { background: var(--press); }
  footer { border-top: 1px solid var(--hover); }
  .end { margin-left: auto; min-height: 38px; }
  .menu button { display: flex; align-items: center; gap: .75rem; width: 100%; min-height: 44px; padding: .4rem .9rem .4rem .6rem; border-radius: 10px; }
  .menu button:hover { background: var(--hover); }
  @media (max-width: 719px) {
    dialog { margin: 0; width: 100vw; height: 100dvh; max-height: none; border-radius: 0; }
    header { padding-top: calc(.4rem + env(safe-area-inset-top)); }
    footer { justify-content: space-between; padding-bottom: calc(.4rem + env(safe-area-inset-bottom)); }
    .end { display: none; }
    .page { padding-inline: 1.1rem; }
  }
</style>
