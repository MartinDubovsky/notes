<script lang="ts">
  import { fade, fly } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import { COLORS } from '../lib/types'
  import { emptyFilter, type Route } from '../lib/util'
  import ColorPicker from './ColorPicker.svelte'
  import Editor from './Editor.svelte'
  import Grid from './Grid.svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import LabelManager from './LabelManager.svelte'
  import Menu from './Menu.svelte'
  import Settings from './Settings.svelte'

  let drawer = $state(false)
  let managing = $state(false)
  let rows = $state(localStorage.getItem('rows') === '1')
  let over = $state(false)
  let scrolled = $state(false)
  let search: HTMLInputElement
  let imageInput: HTMLInputElement
  let fileInput: HTMLInputElement
  let from: 'composer' | 'fab' = 'composer'

  const view = $derived(app.route.view)
  const labelName = $derived(view === 'label' ? app.labelNames.get(app.route.label!) : undefined)
  const title = $derived(view === 'label' ? (labelName ?? t('labels')) : t(view))
  const pinned = $derived(view === 'trash' ? [] : app.visible.filter((n) => n.pinned))
  const others = $derived(view === 'trash' ? app.visible : app.visible.filter((n) => !n.pinned))
  const canCompose = $derived((view === 'notes' || view === 'label') && !app.searching)
  const groupKey = $derived(`${view}/${app.route.label ?? ''}/${app.searching}`)

  const status = $derived.by((): { icon: IconName; text: string; bad?: boolean } => {
    if (app.sync === 'offline') return { icon: 'cloudoff', text: app.pending ? `${t('offline')} (${t('unsynced', { n: app.pending })})` : t('offline') }
    if (app.sync === 'error') return { icon: 'warn', text: t('syncError'), bad: true }
    if (app.pending) return { icon: 'sync', text: t('syncing') }
    return { icon: 'cloud', text: t('synced') }
  })

  $effect(() => {
    document.title = view === 'notes' ? 'Notes' : `${title} – Notes`
  })
  $effect(() => {
    if (view === 'label' && !labelName && app.sync === 'idle') void app.go({ view: 'notes' }, true) // the label is gone
  })

  function visit(r: Route) {
    drawer = false
    app.filter = emptyFilter()
    if (view === r.view && app.route.label === r.label) return scrollTo({ top: 0, behavior: 'smooth' })
    scrollTo(0, 0)
    void app.go(r)
  }

  function toggleRows() {
    rows = !rows
    localStorage.setItem('rows', rows ? '1' : '0')
  }

  function pick(kind: 'image' | 'file', origin: 'composer' | 'fab') {
    from = origin
    ;(kind === 'image' ? imageInput : fileInput).click()
  }
  function picked(e: Event & { currentTarget: HTMLInputElement }) {
    const files = [...(e.currentTarget.files ?? [])]
    e.currentTarget.value = ''
    if (files.length) app.compose('text', from, files)
  }

  function key(e: KeyboardEvent) {
    const typing = (e.target as Element).closest?.('input, textarea, select, dialog, [popover]')
    if (typing || e.ctrlKey || e.metaKey || e.altKey || document.querySelector('dialog[open]')) return
    if (e.key === 'n' || e.key === 'c') app.compose('text', 'composer')
    else if (e.key === 'l') app.compose('list', 'composer')
    else if (e.key === '/') search.focus()
    else return
    e.preventDefault()
  }

  const carriesFiles = (e: DragEvent) => e.dataTransfer?.types.includes('Files') ?? false
  function dropped(e: DragEvent) {
    over = false
    if (!carriesFiles(e)) return
    e.preventDefault()
    const files = [...(e.dataTransfer?.files ?? [])]
    if (!files.length) return
    if (app.open && !app.open.trashedAt) app.attach(app.open.id, files)
    else if (!app.open) app.compose('text', 'composer', files)
  }
  function pasted(e: ClipboardEvent) {
    const files = [...(e.clipboardData?.files ?? [])]
    if (files.length && !app.open && !document.querySelector('dialog[open]')) app.compose('text', 'composer', files)
  }
</script>

<svelte:window onkeydown={key} onscroll={() => (scrolled = scrollY > 6)} onpaste={pasted} ondragover={(e) => carriesFiles(e) && (e.preventDefault(), (over = true))}
  ondragleave={(e) => !e.relatedTarget && (over = false)} ondrop={dropped} />

{#snippet nav(icon: IconName, text: string, r: Route)}
  {const on = $derived(view === r.view && app.route.label === r.label)}
  <button class={['nav', { on }]} aria-current={on ? 'page' : undefined} onclick={() => visit(r)}><Icon name={icon} /><span>{text}</span></button>
{/snippet}

<a class="skip" href="#main" onclick={(e) => (e.preventDefault(), document.getElementById('main')?.focus())}>{t('skip')}</a>
<div class="shell">
  {#if drawer}<button class="scrim" aria-label={t('close')} transition:fade={{ duration: 180 }} onclick={() => (drawer = false)}></button>{/if}
  <aside class={{ shown: drawer }}>
    <a class="brand" href="#/" onclick={(e) => (e.preventDefault(), visit({ view: 'notes' }))}><img src="/icon.svg" alt="" width="36" height="36" />Notes</a>
    <nav aria-label={t('menu')}>
      {@render nav('note', t('notes'), { view: 'notes' })}
      {@render nav('archive', t('archive'), { view: 'archive' })}
      {@render nav('trash', t('trash'), { view: 'trash' })}
      <div class="head"><h2>{t('labels')}</h2><button class="icon-btn" aria-label={t('labelEdit')} title={t('labelEdit')} onclick={() => ((managing = true), (drawer = false))}><Icon name="edit" size={18} /></button></div>
      {#each app.labels as l (l.id)}{@render nav('label', l.name, { view: 'label', label: l.id })}{/each}
      {#if !app.labels.length}<p class="hint none">{t('noLabels')}</p>{/if}
    </nav>
    <button class="nav" onclick={() => ((drawer = false), void app.go({ ...app.route, note: undefined, panel: 'settings' }))}><Icon name="settings" /><span>{t('settings')}</span></button>
  </aside>

  <div class="main">
    <header class={{ scrolled }}>
      <button class="icon-btn burger" aria-label={t('menu')} onclick={() => (drawer = true)}><Icon name="menu" /></button>
      <search>
        <Icon name="search" size={20} />
        <input bind:this={search} type="search" bind:value={app.filter.text} placeholder={t('search')} aria-label={t('search')} enterkeyhint="search"
          onkeydown={(e) => { if (e.key === 'Escape') { app.filter = emptyFilter(); e.currentTarget.blur() } else if (e.key === 'Enter') e.currentTarget.blur() }} />
        {#if app.searching}<button class="icon-btn" aria-label={t('clearSearch')} onclick={() => (app.filter = emptyFilter())}><Icon name="close" size={20} /></button>{/if}
      </search>
      <button class={['icon-btn', { bad: status.bad, spin: status.icon === 'sync' }]} aria-label={status.text} title={status.text} onclick={() => (app.toast(status.text), void app.syncNow())}><Icon name={status.icon} /></button>
      <button class="icon-btn" aria-label={rows ? 'Grid' : 'Rows'} aria-pressed={rows} onclick={toggleRows}><Icon name={rows ? 'grid' : 'rows'} /></button>
    </header>

    <main id="main" tabindex="-1">
      <div class="filters" role="group" aria-label={t('search')}>
        {#each [['list', 'kindList', 'list'], ['image', 'kindImage', 'image'], ['audio', 'kindAudio', 'mic'], ['file', 'kindFile', 'file']] as const as [kind, text, icon] (kind)}
          <button aria-pressed={app.filter.kind === kind} onclick={() => (app.filter.kind = app.filter.kind === kind ? '' : kind)}><Icon name={icon} size={17} />{t(text)}</button>
        {/each}
        <Menu icon="palette" label={t('color')}>{#snippet children(close)}<ColorPicker value={COLORS.find((c) => c === app.filter.color) ?? 'default'} onpick={(c) => (close(), (app.filter.color = c === 'default' ? '' : c))} />{/snippet}</Menu>
      </div>

      {#if canCompose}
        <div class="composer" style:view-transition-name={app.morph === 'composer' && !app.open ? 'note' : 'none'}>
          <button class="write" onclick={() => app.compose('text', 'composer')}>{t('compose')}</button>
          <button class="icon-btn" aria-label={t('newList')} title={t('newList')} onclick={() => app.compose('list', 'composer')}><Icon name="list" /></button>
          <button class="icon-btn" aria-label={t('newImage')} title={t('newImage')} onclick={() => pick('image', 'composer')}><Icon name="image" /></button>
          <button class="icon-btn" aria-label={t('newAudio')} title={t('newAudio')} onclick={() => app.compose('audio', 'composer')}><Icon name="mic" /></button>
          <button class="icon-btn" aria-label={t('newFile')} title={t('newFile')} onclick={() => pick('file', 'composer')}><Icon name="clip" /></button>
        </div>
      {/if}

      {#if view !== 'notes'}<h1>{title}</h1>{/if}
      {#if view === 'trash' && app.visible.length}
        <p class="bin">{t('trashNote')} <button class="btn danger" onclick={() => app.emptyTrash()}>{t('emptyTrashAction')}</button></p>
      {/if}

      {#key groupKey}
        <div class="groups" in:fade={{ duration: 160 }}>
          {#if pinned.length}
            <section aria-label={t('pinned')}>
              <h2 class="group">{t('pinned')}</h2>
              <Grid notes={pinned} {rows} sortable swipeable />
            </section>
          {/if}
          {#if others.length}
            <section aria-label={t('others')}>
              {#if pinned.length}<h2 class="group">{t('others')}</h2>{/if}
              <Grid notes={others} {rows} sortable={view !== 'trash'} swipeable />
            </section>
          {/if}
          {#if !app.visible.length}
            {const which = $derived(app.searching ? (['nothingFound', 'nothingFoundHint'] as const) : view === 'archive' ? (['emptyArchive', 'emptyArchiveHint'] as const) : view === 'trash' ? (['emptyTrash', 'emptyTrashHint'] as const) : view === 'label' ? (['emptyLabel', 'emptyLabelHint'] as const) : (['emptyNotes', 'emptyNotesHint'] as const))}
            <div class="empty" in:fly={{ y: 14, duration: 320, delay: 60 }}>
              <div class="slips" aria-hidden="true"><i></i><i></i><i></i></div>
              <p><b>{t(which[0])}</b></p>
              <p>{t(which[1])}</p>
            </div>
          {/if}
        </div>
      {/key}
    </main>
  </div>

  <div class="dock">
    <button onclick={() => app.compose('list', 'fab')}><Icon name="list" /><span>{t('short_list')}</span></button>
    <button onclick={() => pick('image', 'fab')}><Icon name="image" /><span>{t('short_image')}</span></button>
    <button class="fab" aria-label={t('newNote')} style:view-transition-name={app.morph === 'fab' && !app.open ? 'note' : 'none'} onclick={() => app.compose('text', 'fab')}><Icon name="plus" size={28} /></button>
    <button onclick={() => app.compose('audio', 'fab')}><Icon name="mic" /><span>{t('short_audio')}</span></button>
    <button onclick={() => pick('file', 'fab')}><Icon name="clip" /><span>{t('short_file')}</span></button>
  </div>
</div>

<input bind:this={imageInput} type="file" accept="image/*" multiple hidden onchange={picked} />
<input bind:this={fileInput} type="file" multiple hidden onchange={picked} />
{#if app.route.note && app.open}<Editor />{/if}
{#if app.route.panel === 'settings'}<Settings />{/if}
{#if managing}<LabelManager onclose={() => (managing = false)} />{/if}
{#if over}<div class="drop" transition:fade={{ duration: 120 }}><span><Icon name="upload" size={34} />{t('dropHere')}</span></div>{/if}

<style>
  .skip { position: fixed; left: 1rem; top: -4rem; z-index: 50; background: var(--ink); color: var(--bg); padding: .6rem 1rem; border-radius: 10px; }
  .skip:focus { top: 1rem; }
  .shell { display: grid; grid-template-columns: 252px minmax(0, 1fr); min-height: 100dvh; }
  aside { position: sticky; top: 0; height: 100dvh; display: flex; flex-direction: column; gap: .5rem; padding: 1rem .75rem calc(.75rem + env(safe-area-inset-bottom)) calc(.75rem + env(safe-area-inset-left)); }
  nav { flex: 1; overflow-y: auto; min-height: 0; margin: 0 -.25rem; padding: 0 .25rem; }
  .brand { display: flex; align-items: center; gap: .7rem; font: 700 1.5rem var(--display); text-decoration: none; padding: .1rem .5rem .8rem; border-radius: 10px; }
  .nav { display: flex; align-items: center; gap: .9rem; width: 100%; min-height: 44px; padding: .5rem .9rem; border-radius: 12px; text-align: left; font-weight: 500; transition: background-color .15s, color .15s; }
  .nav span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .nav:hover { background: var(--hover); }
  .on { background: var(--ink) !important; color: var(--bg); }
  .head { display: flex; align-items: center; justify-content: space-between; padding: 1rem 0 .2rem .9rem; }
  .head h2, .group { font: 600 .92rem var(--sans); color: var(--muted); }
  .none { padding: .2rem .9rem; }
  .main { min-width: 0; padding: 0 1.5rem 3rem .5rem; }
  header { position: sticky; top: 0; z-index: 10; display: flex; align-items: center; gap: .25rem; padding: calc(.9rem + env(safe-area-inset-top)) 0 .7rem; background: var(--bg); transition: box-shadow .2s, background-color .25s; }
  .scrolled { box-shadow: 0 10px 14px -14px rgb(0 0 0 / .45); }
  .burger { display: none; }
  search { flex: 1; max-width: 660px; margin-right: auto; display: flex; align-items: center; gap: .6rem; height: 48px; padding: 0 .3rem 0 1rem; border-radius: 14px; background: var(--sunken); transition: background-color .15s, box-shadow .15s; color: var(--muted); }
  search:focus-within { background: var(--surface); box-shadow: 0 0 0 2px var(--accent); }
  search input { flex: 1; min-width: 0; height: 100%; border: 0; background: none; outline: none; color: var(--ink); appearance: none; }
  search input::-webkit-search-cancel-button { display: none; }
  .bad { color: var(--accent); }
  .spin :global(svg) { animation: spin 1.4s linear infinite; }
  @keyframes spin { to { transform: rotate(-360deg); } }
  main { outline: none; }
  .filters { display: flex; align-items: center; gap: .4rem; overflow-x: auto; scrollbar-width: none; padding: .1rem 0 .9rem; }
  .filters > button { flex: none; display: inline-flex; align-items: center; gap: .4rem; min-height: 36px; padding: 0 .85rem; border-radius: 10px; border: 1.5px solid var(--line); font-size: .92rem; font-weight: 500; transition: background-color .15s, color .15s, border-color .15s; }
  .filters > button[aria-pressed='true'] { background: var(--ink); color: var(--bg); border-color: var(--ink); }
  .composer { display: flex; align-items: center; max-width: 660px; margin: 0 0 1.4rem; padding: .35rem .5rem; background: var(--surface); border-radius: var(--radius); box-shadow: var(--shadow-1); transition: box-shadow .2s; }
  .composer:hover { box-shadow: var(--shadow-2); }
  .write { flex: 1; min-height: 46px; padding: 0 .8rem; text-align: left; color: var(--muted); border-radius: 10px; }
  h1 { font-size: 1.7rem; padding: .2rem 0 1rem; overflow-wrap: anywhere; }
  .group { padding: 0 .2rem .6rem; }
  section + section { margin-top: 1.8rem; }
  .bin { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .5rem 1rem; color: var(--muted); padding-bottom: 1rem; }
  .empty { display: grid; justify-items: center; gap: .35rem; padding: 9vh 1rem; text-align: center; color: var(--muted); }
  .empty b { font: 650 1.3rem var(--display); color: var(--ink); }
  .slips { position: relative; width: 150px; height: 116px; margin-bottom: 1rem; }
  .slips i { position: absolute; width: 84px; height: 92px; left: 33px; top: 12px; border-radius: 12px; background: var(--c-blue); rotate: -13deg; translate: -26px 4px; }
  .slips i:nth-child(2) { background: var(--c-yellow); rotate: 11deg; translate: 26px 2px; }
  .slips i:nth-child(3) { background: var(--surface); rotate: 0deg; translate: 0 0; box-shadow: var(--shadow-2); clip-path: polygon(0 0, 62px 0, 84px 22px, 84px 92px, 0 92px); }
  .dock { display: none; }
  .scrim { position: fixed; inset: 0; z-index: 20; background: var(--scrim); }
  .drop { position: fixed; inset: 0; z-index: 60; padding: 1rem; background: var(--scrim); pointer-events: none; }
  .drop span { height: 100%; display: grid; place-content: center; justify-items: center; gap: .8rem; border: 3px dashed #fff; border-radius: 20px; color: #fff; font: 650 1.4rem var(--display); }

  @media (max-width: 959px) {
    .shell { grid-template-columns: minmax(0, 1fr); }
    .main { padding: 0 max(1rem, env(safe-area-inset-right)) 3rem max(1rem, env(safe-area-inset-left)); }
    .burger { display: inline-grid; margin-left: -.4rem; }
    aside { position: fixed; z-index: 21; left: 0; width: min(300px, 84vw); background: var(--bg); box-shadow: var(--shadow-3); translate: -105% 0; visibility: hidden; transition: translate .3s var(--ease), visibility .3s; padding-top: calc(1rem + env(safe-area-inset-top)); }
    .shown { translate: 0 0; visibility: visible; }
  }
  @media (max-width: 719px) {
    .main { padding-inline: .75rem; padding-bottom: calc(100px + env(safe-area-inset-bottom)); }
    .composer { display: none; }
    header { padding-top: calc(.6rem + env(safe-area-inset-top)); padding-bottom: .5rem; }
    .dock {
      position: fixed; z-index: 15; inset: auto 0 0; display: grid; grid-template-columns: 1fr 1fr 76px 1fr 1fr; align-items: center; justify-items: center; height: calc(66px + env(safe-area-inset-bottom)); padding-bottom: env(safe-area-inset-bottom);
      background: var(--surface); box-shadow: 0 -1px 0 var(--line);
    }
    .dock button { display: grid; justify-items: center; gap: 1px; width: 100%; padding: .4rem 0; font-size: .76rem; font-weight: 550; color: var(--muted); }
    .dock button:active { color: var(--ink); }
    .dock .fab { width: 60px; height: 60px; place-items: center; border-radius: 20px; margin-top: -24px; background: var(--accent); color: var(--accent-ink); box-shadow: var(--shadow-2); transition: transform .16s var(--ease); }
    .dock .fab:active { transform: scale(.92); color: var(--accent-ink); }
  }
</style>
