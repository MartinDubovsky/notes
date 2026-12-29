<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'

  /** A button with a panel. The popover API keeps the panel above dialogs and closes it on Esc or a tap outside. */
  let { icon, label, children, disabled = false }: { icon: IconName; label: string; children: Snippet<[() => void]>; disabled?: boolean } = $props()
  const id = $props.id()
  let button: HTMLButtonElement
  let panel: HTMLElement
  let open = $state(false)

  function toggled(e: ToggleEvent) {
    open = e.newState === 'open'
    if (open) place()
  }

  function place() {
    const b = button.getBoundingClientRect()
    const { offsetWidth: w, offsetHeight: h } = panel
    const x = Math.min(Math.max(8, b.left + b.width / 2 - w / 2), innerWidth - w - 8)
    const above = b.top - h - 8
    const y = above >= 8 ? above : Math.min(b.bottom + 8, innerHeight - h - 8)
    panel.style.left = `${x}px`
    panel.style.top = `${Math.max(8, y)}px`
    panel.style.transformOrigin = `${b.left + b.width / 2 - x}px ${above >= 8 ? '100%' : '0'}`
  }
</script>

<button bind:this={button} class={['icon-btn', { open }]} type="button" aria-label={label} title={label} popovertarget={id} aria-expanded={open} {disabled}><Icon name={icon} /></button>
<div bind:this={panel} {id} class="panel" popover ontoggle={toggled} data-nodrag>
  {#if open}{@render children(() => panel.hidePopover())}{/if}
</div>

<style>
  .open { background: var(--press); }
  .panel {
    position: fixed; margin: 0; border: 0; padding: .5rem; border-radius: 16px; background: var(--raised); color: var(--ink); box-shadow: var(--shadow-3);
    pointer-events: auto; max-width: calc(100vw - 16px); max-height: min(420px, calc(100dvh - 16px)); overflow: auto; min-width: 60px; inset: auto;
    opacity: 0; transform: scale(.92); transition: opacity .16s, transform .2s var(--ease), overlay .2s allow-discrete, display .2s allow-discrete;
  }
  .panel:popover-open { opacity: 1; transform: none; }
  @starting-style { .panel:popover-open { opacity: 0; transform: scale(.92); } }
</style>
