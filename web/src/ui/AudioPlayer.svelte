<script lang="ts" module>
  let current: HTMLAudioElement | undefined // only one recording plays at a time
</script>

<script lang="ts">
  import { app, type Attachment } from '../lib/app.svelte'
  import { t } from '../lib/i18n.svelte'
  import { clock } from '../lib/util'
  import Icon from './Icon.svelte'

  let { file, compact = false }: { file: Attachment; compact?: boolean } = $props()
  let audio: HTMLAudioElement
  let playing = $state(false)
  let time = $state(0)
  let duration = $state(0)
  let broken = $state(false)
  let probing = false

  // Chrome's recordings carry no length. Jumping to the far end makes the browser find it.
  function loaded() {
    if (Number.isFinite(audio.duration)) duration = audio.duration
    else {
      probing = true
      audio.currentTime = 1e7
    }
  }
  function moved() {
    if (probing) {
      if (!Number.isFinite(audio.duration)) return
      probing = false
      duration = audio.duration
      audio.currentTime = 0
    } else time = audio.currentTime
  }
  async function toggle() {
    if (broken) return app.toast(t('cannotPlay'))
    if (!audio.paused) return audio.pause()
    if (current !== audio) current?.pause()
    current = audio
    try {
      await audio.play()
    } catch (e) {
      if ((e as Error).name === 'NotSupportedError') {
        broken = true
        app.toast(t('cannotPlay'))
      }
    }
  }
  $effect(() => () => {
    if (current === audio) current = undefined
  })
</script>

<div class={['player', { compact }]} data-nodrag>
  <audio bind:this={audio} src={file.src} preload="metadata" onloadedmetadata={loaded} ondurationchange={moved} ontimeupdate={moved}
    onplay={() => (playing = true)} onpause={() => (playing = false)} onended={() => ((audio.currentTime = 0), (time = 0))} onerror={() => (broken = true)}></audio>
  <button type="button" class="play" aria-label="{playing ? t('pause') : t('play')}: {file.name}" onclick={toggle}><Icon name={playing ? 'pause' : 'play'} size={20} /></button>
  <input type="range" min="0" max={duration || 1} step="0.05" value={time} aria-label={t('position')} style:--part="{duration ? (time / duration) * 100 : 0}%"
    oninput={(e) => (audio.currentTime = time = Number(e.currentTarget.value))} disabled={!duration} />
  <span class="time">{clock(playing || time ? time : duration)}</span>
</div>

<style>
  .player { display: flex; align-items: center; gap: .7rem; min-width: 0; flex: 1; }
  .play { flex: none; width: 42px; height: 42px; border-radius: 50%; display: grid; place-items: center; background: var(--ink); color: var(--bg); transition: transform .15s var(--ease); }
  .play:active { transform: scale(.9); }
  .compact .play { width: 34px; height: 34px; }
  .time { font-variant-numeric: tabular-nums; font-size: .85rem; min-width: 2.4em; text-align: right; }
  input { flex: 1; min-width: 0; height: 28px; margin: 0; appearance: none; background: none; cursor: pointer; }
  input:disabled { opacity: 1; cursor: default; }
  input::-webkit-slider-runnable-track { height: 5px; border-radius: 3px; background: linear-gradient(to right, var(--accent) var(--part), var(--press) var(--part)); }
  input::-moz-range-track { height: 5px; border-radius: 3px; background: linear-gradient(to right, var(--accent) var(--part), var(--press) var(--part)); }
  input::-webkit-slider-thumb { appearance: none; width: 15px; height: 15px; margin-top: -5px; border-radius: 50%; background: var(--accent); }
  input::-moz-range-thumb { width: 15px; height: 15px; border: 0; border-radius: 50%; background: var(--accent); }
</style>
