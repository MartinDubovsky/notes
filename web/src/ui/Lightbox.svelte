<script lang="ts">
  import { app, type Attachment } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'

  let { images, index = $bindable(), readonly }: { images: Attachment[]; index: number; readonly: boolean } = $props()
  let dialog = $state<HTMLDialogElement>()
  const image = $derived(images[index])
  const step = (d: number) => (index = Math.min(images.length - 1, Math.max(0, index + d)))
  const close = () => (index = -1)

  $effect(() => {
    if (!image) index = images.length && index >= 0 ? images.length - 1 : -1
    else if (dialog && !dialog.open) dialog.showModal()
  })

  let from = 0
  let shift = $state(0)
  function down(e: PointerEvent) {
    if (e.pointerType === 'touch' && e.isPrimary && (visualViewport?.scale ?? 1) === 1) from = e.clientX
  }
  function move(e: PointerEvent) {
    if (from) shift = e.clientX - from
  }
  function up() {
    if (Math.abs(shift) > 70) step(shift < 0 ? 1 : -1)
    from = shift = 0
  }
</script>

{#if image}
  <dialog bind:this={dialog} aria-label={image.name} oncancel={(e) => (e.preventDefault(), e.stopPropagation(), close())}
    onkeydown={(e) => (e.key === 'ArrowRight' ? step(1) : e.key === 'ArrowLeft' ? step(-1) : undefined)}>
    <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
    <div class="stage" onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} onclick={(e) => e.target === e.currentTarget && close()}>
      {#key image.id}<img src={image.src} alt={image.name} style:translate="{shift}px 0" draggable="false" />{/key}
    </div>
    <div class="bar">
      <button class="icon-btn" aria-label={t('close')} onclick={close}><Icon name="close" /></button>
      <span>{image.name}</span>
      <a class="icon-btn" href={image.pending ? image.src : `${image.src}?download`} download={image.name} aria-label={t('download')}><Icon name="download" /></a>
      {#if !readonly}<button class="icon-btn" aria-label={t('removeFile')} onclick={() => app.detach(image.id)}><Icon name="trash" /></button>{/if}
    </div>
    {#if index > 0}<button class="icon-btn nav left" aria-label={t('previous')} onclick={() => step(-1)}><Icon name="left" size={28} /></button>{/if}
    {#if index < images.length - 1}<button class="icon-btn nav right" aria-label={t('next')} onclick={() => step(1)}><Icon name="right" size={28} /></button>{/if}
  </dialog>
{/if}

<style>
  dialog { width: 100vw; height: 100dvh; background: rgb(8 10 16 / .95); color: #fff; }
  dialog[open] { animation: in .2s; }
  .stage { width: 100%; height: 100%; display: grid; place-items: center; touch-action: pinch-zoom; }
  img { max-width: 100vw; max-height: 100dvh; object-fit: contain; animation: grow .28s var(--ease); }
  .bar { position: absolute; inset: 0 0 auto; display: flex; align-items: center; gap: .25rem; padding: calc(.5rem + env(safe-area-inset-top)) .5rem 1.5rem; background: linear-gradient(rgb(0 0 0 / .6), transparent); }
  .bar span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-left: .3rem; }
  .icon-btn { --hover: rgb(255 255 255 / .16); --press: rgb(255 255 255 / .26); }
  .nav { position: absolute; top: calc(50% - 24px); width: 48px; height: 48px; background: rgb(0 0 0 / .45); }
  .left { left: .75rem; } .right { right: .75rem; }
  @keyframes in { from { opacity: 0; } }
  @keyframes grow { from { opacity: 0; transform: scale(.94); } }
</style>
