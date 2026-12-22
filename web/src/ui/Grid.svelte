<script lang="ts">
  import { untrack } from 'svelte'
  import { fade, scale } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import type { LocalNote } from '../lib/types'
  import { masonry } from '../lib/util'
  import Card from './Card.svelte'

  let { notes, rows, sortable, swipeable }: { notes: LocalNote[]; rows: boolean; sortable: boolean; swipeable: boolean } = $props()

  const STEP = 24
  let grid: HTMLElement
  let width = $state(0)
  let limit = $state(STEP)
  let animate = $state(false)
  let version = $state(0)
  const heights = new Map<string, number>()

  interface Drag { id: string; order: string[]; x: number; y: number; dx: number; dy: number }
  let drag = $state.raw<Drag>()
  let swipe = $state.raw<{ id: string; x: number; leaving: boolean }>()

  const byId = $derived(new Map(notes.map((n) => [n.id, n])))
  const shown = $derived(drag ? drag.order.map((id) => byId.get(id)).filter((n) => n !== undefined) : notes.slice(0, limit))
  const gap = $derived(width < 600 ? 9 : 14)
  const columns = $derived(rows ? 1 : Math.max(width < 340 ? 1 : 2, Math.floor((width + gap) / (238 + gap))))
  const column = $derived(rows ? Math.min(width, 620) : (width - gap * (columns - 1)) / columns)
  const inset = $derived(rows ? (width - column) / 2 : 0)
  const layout = $derived.by(() => {
    void version
    return masonry(shown.map((n) => heights.get(n.id) ?? 120), columns, column, gap)
  })

  const observer = new ResizeObserver((entries) => {
    for (const e of entries) {
      const el = e.target as HTMLElement
      const h = el.offsetHeight
      if (h) heights.set(el.dataset.id!, h)
    }
    version++
  })
  function measure(el: HTMLElement) {
    heights.set(el.dataset.id!, el.offsetHeight)
    untrack(() => version++)
    observer.observe(el)
    return () => observer.unobserve(el)
  }

  // Cards glide only when their order changes, not while the window is being resized.
  let settle: ReturnType<typeof setTimeout>
  $effect(() => {
    void width
    void rows
    animate = false
    clearTimeout(settle)
    settle = setTimeout(() => (animate = true), 120)
  })

  function more(el: HTMLElement) {
    const io = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && (limit += STEP), { rootMargin: '1500px' })
    io.observe(el)
    return () => io.disconnect()
  }

  // --- moving and swiping ---

  let start: { id: string; x: number; y: number; touch: boolean; pointer: number; el: HTMLElement } | undefined
  let hold: ReturnType<typeof setTimeout> | undefined
  let blockClick = false
  let changedAt = 0
  let pointer = { x: 0, y: 0 }
  let scroller = 0

  function down(e: PointerEvent, n: LocalNote) {
    if (e.button !== 0 || !e.isPrimary || drag || swipe || (e.target as Element).closest('[data-nodrag]')) return
    const el = e.currentTarget as HTMLElement
    start = { id: n.id, x: e.clientX, y: e.clientY, touch: e.pointerType === 'touch', pointer: e.pointerId, el }
    blockClick = false
    if (start.touch && sortable) hold = setTimeout(() => begin(true), 380)
  }

  function begin(buzz: boolean) {
    if (!start) return
    const i = shown.findIndex((n) => n.id === start!.id)
    const box = layout.boxes[i]
    if (!box) return
    if (buzz) navigator.vibrate?.(12)
    pointer = { x: start.x, y: start.y }
    const r = grid.getBoundingClientRect()
    drag = { id: start.id, order: shown.map((n) => n.id), x: box.x + inset, y: box.y, dx: start.x - r.left - box.x - inset, dy: start.y - r.top - box.y }
    capture()
    scroller = requestAnimationFrame(edge)
  }

  function capture() {
    try {
      start?.el.setPointerCapture(start.pointer)
    } catch {
      // the pointer is already gone
    }
  }

  function move(e: PointerEvent) {
    if (!start || e.pointerId !== start.pointer) return
    const dx = e.clientX - start.x
    const dy = e.clientY - start.y
    if (drag) {
      pointer = { x: e.clientX, y: e.clientY }
      follow()
    } else if (swipe) swipe = { ...swipe, x: dx }
    else if (Math.hypot(dx, dy) > 7) {
      clearTimeout(hold)
      if (!start.touch) {
        if (sortable) begin(false)
        else start = undefined
      } else if (swipeable && Math.abs(dx) > Math.abs(dy) * 1.4) {
        swipe = { id: start.id, x: dx, leaving: false }
        capture()
      } else start = undefined
    }
  }

  function follow() {
    if (!drag) return
    const r = grid.getBoundingClientRect()
    const px = pointer.x - r.left
    const py = pointer.y - r.top
    let { order } = drag
    if (performance.now() - changedAt > 180) {
      const over = shown.findIndex((n, i) => {
        const b = layout.boxes[i]!
        return n.id !== drag!.id && px > b.x + inset && px < b.x + inset + column && py > b.y && py < b.y + (heights.get(n.id) ?? 0)
      })
      const target = shown[over]?.id
      if (target) {
        const to = order.indexOf(target)
        order = order.filter((x) => x !== drag!.id)
        order.splice(to, 0, drag.id)
        changedAt = performance.now()
      }
    }
    drag = { ...drag, order, x: px - drag.dx, y: py - drag.dy }
  }

  function edge() {
    if (!drag) return
    const zone = 90
    const speed = pointer.y < zone ? pointer.y - zone : pointer.y > innerHeight - zone ? pointer.y - innerHeight + zone : 0
    if (speed) {
      scrollBy(0, speed / 6)
      follow()
    }
    scroller = requestAnimationFrame(edge)
  }

  function up(e: PointerEvent) {
    clearTimeout(hold)
    if (!start || e.pointerId !== start.pointer) return
    if (drag) {
      blockClick = true
      const { id, order } = drag
      if (e.type === 'pointerup' && notes.findIndex((n) => n.id === id) !== order.indexOf(id)) app.place(id, [...order, ...notes.slice(order.length).map((n) => n.id)])
      end()
    } else if (swipe) {
      blockClick = true
      const n = byId.get(swipe.id)
      if (e.type === 'pointerup' && n && Math.abs(swipe.x) > Math.min(110, column * 0.45)) {
        swipe = { ...swipe, x: Math.sign(swipe.x) * innerWidth, leaving: true }
        setTimeout(() => {
          if (n.trashedAt) app.trash(n)
          else app.archive(n)
          swipe = undefined
        }, 170)
      } else {
        swipe = { ...swipe, x: 0, leaving: true }
        setTimeout(() => (swipe = undefined), 200)
      }
    }
    start = undefined
    setTimeout(() => (blockClick = false), 50)
  }

  function end() {
    cancelAnimationFrame(scroller)
    drag = undefined
  }

  function guard(el: HTMLElement) {
    // Without this the browser would start to scroll in the middle of a move.
    const stop = (e: TouchEvent) => (drag || swipe) && e.cancelable && e.preventDefault()
    el.addEventListener('touchmove', stop, { passive: false })
    const click = (e: MouseEvent) => {
      if (!blockClick) return
      e.preventDefault()
      e.stopPropagation()
    }
    el.addEventListener('click', click, true)
    return () => {
      el.removeEventListener('touchmove', stop)
      el.removeEventListener('click', click, true)
    }
  }

  const place = (n: LocalNote, i: number) => {
    if (drag?.id === n.id) return `translate(${drag.x}px, ${drag.y}px)`
    const b = layout.boxes[i]!
    const slide = swipe?.id === n.id ? swipe.x : 0
    return `translate(${b.x + inset + slide}px, ${b.y}px)`
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class={['grid', { animate, busy: drag || swipe }]} bind:this={grid} bind:clientWidth={width} style:height="{layout.height}px" {@attach guard}
  oncontextmenu={(e) => start?.touch && e.preventDefault()}>
  {#if width}
    {#each shown as n, i (n.id)}
      <div class={['slot', { drag: drag?.id === n.id, swipe: swipe?.id === n.id && !swipe.leaving }]} data-id={n.id}
        style:width="{column}px" style:transform={place(n, i)} style:opacity={swipe?.id === n.id ? 1 - Math.min(0.75, Math.abs(swipe.x) / 260) : null} {@attach measure}
        onpointerdown={(e) => down(e, n)} onpointermove={move} onpointerup={up} onpointercancel={up}>
        <div class="pop" in:scale={{ start: 0.94, duration: animate ? 240 : 0 }} out:fade={{ duration: app.searching ? 0 : 130 }}><Card note={n} /></div>
      </div>
    {/each}
  {/if}
</div>
{#if notes.length > limit}
  <!-- A new element each time: an observer reports only changes, and one step may not fill the screen. -->
  {#key limit}<div {@attach more}></div>{/key}
{/if}

<style>
  .grid { position: relative; width: 100%; }
  .slot { position: absolute; top: 0; left: 0; touch-action: pan-y; }
  .animate .slot { transition: transform .34s var(--ease), opacity .2s; }
  .animate .slot.drag, .animate .slot.swipe { transition: none; }
  .pop { border-radius: var(--radius); filter: drop-shadow(0 1px 1.5px rgb(24 32 58 / .13)); transition: filter .2s, scale .2s var(--ease); }
  .drag { z-index: 5; cursor: grabbing; }
  .drag .pop { scale: 1.035; filter: drop-shadow(0 16px 24px rgb(24 32 58 / .3)); }
  .busy { user-select: none; }
  @media (hover: hover) { .grid:not(.busy) .slot:hover .pop { filter: drop-shadow(0 5px 10px rgb(24 32 58 / .18)); } .grid:not(.busy) .slot:hover { z-index: 1; } }
</style>
