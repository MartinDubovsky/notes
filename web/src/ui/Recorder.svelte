<script lang="ts">
  import { slide } from 'svelte/transition'
  import { app } from '../lib/app.svelte'
  import { t, whenFull } from '../lib/i18n.svelte'
  import { canRecord, recordingFormat } from '../lib/media'
  import { clock } from '../lib/util'
  import Icon from './Icon.svelte'

  let { noteId, onend }: { noteId: string; onend: () => void } = $props()
  let canvas = $state<HTMLCanvasElement>()
  let seconds = $state(0)
  let live = $state(false)

  let recorder: MediaRecorder | undefined
  let keep = true
  let gone = false

  $effect(() => {
    void begin(noteId)
    return () => {
      gone = true
      if (recorder?.state === 'recording') recorder.stop() // closing the note keeps what was said
    }
  })

  async function begin(target: string) {
    if (!canRecord()) {
      app.toast(t('micMissing'))
      return onend()
    }
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } })
    } catch (e) {
      app.toast(t((e as Error).name === 'NotFoundError' ? 'micMissing' : 'micDenied'))
      return onend()
    }
    const stopTracks = () => stream.getTracks().forEach((x) => x.stop())
    if (gone) return stopTracks()
    const format = recordingFormat()!
    const type = format.split(';')[0]!
    const chunks: Blob[] = []
    const started = Date.now()
    recorder = new MediaRecorder(stream, { mimeType: format, audioBitsPerSecond: 64_000 })
    recorder.ondataavailable = (e) => e.data.size && chunks.push(e.data)
    recorder.onstop = () => {
      stopTracks()
      void ctx.close()
      cancelAnimationFrame(frame)
      if (keep && chunks.length) {
        const ext = type === 'audio/mp4' ? 'm4a' : type === 'audio/ogg' ? 'ogg' : 'webm'
        app.attach(target, [new File(chunks, `${t('recordingName', { when: whenFull(started) }).replace(/[:/]/g, '.')}.${ext}`, { type })])
      }
      if (!gone) onend()
    }
    recorder.start(1000)
    live = true

    const ctx = new AudioContext()
    const analyser = ctx.createAnalyser()
    analyser.fftSize = 512
    ctx.createMediaStreamSource(stream).connect(analyser)
    const data = new Uint8Array(analyser.fftSize)
    const bars: number[] = []
    let last = 0
    let frame = requestAnimationFrame(function draw(now) {
      frame = requestAnimationFrame(draw)
      seconds = (Date.now() - started) / 1000
      if (now - last < 60 || !canvas) return
      last = now
      analyser.getByteTimeDomainData(data)
      bars.push(Math.min(1, Math.max(...data.map((v) => Math.abs(v - 128))) / 70))
      const { clientWidth: w, clientHeight: h } = canvas
      const r = devicePixelRatio
      if (canvas.width !== Math.round(w * r)) {
        canvas.width = Math.round(w * r)
        canvas.height = Math.round(h * r)
      }
      const g = canvas.getContext('2d')!
      g.setTransform(r, 0, 0, r, 0, 0)
      g.clearRect(0, 0, w, h)
      g.fillStyle = getComputedStyle(canvas).color
      const n = Math.floor(w / 5)
      bars.splice(0, bars.length - n)
      bars.forEach((b, i) => {
        const y = Math.max(3, b * h)
        g.beginPath()
        g.roundRect(w - (bars.length - i) * 5, (h - y) / 2, 3, y, 1.5)
        g.fill()
      })
    })
  }

  function stop(save: boolean) {
    keep = save
    if (recorder?.state === 'recording') recorder.stop()
    else onend()
  }
</script>

<div class="rec" transition:slide={{ duration: 220 }} role="group" aria-label={t('recording')}>
  <button type="button" class="icon-btn" aria-label={t('discardRecording')} title={t('discardRecording')} onclick={() => stop(false)}><Icon name="trash" /></button>
  <span class={['dot', { live }]}></span>
  <span class="time" role="timer">{clock(seconds)}</span>
  <canvas bind:this={canvas}></canvas>
  <button type="button" class="stop" aria-label={t('stopRecording')} title={t('stopRecording')} disabled={!live} onclick={() => stop(true)}><Icon name="stop" size={24} /></button>
</div>

<style>
  .rec { display: flex; align-items: center; gap: .6rem; padding: .6rem .75rem; border-top: 1px solid var(--hover); }
  .dot { width: 10px; height: 10px; border-radius: 50%; background: var(--muted); }
  .live { background: var(--accent); animation: pulse 1.2s ease-in-out infinite; }
  .time { font-variant-numeric: tabular-nums; min-width: 2.6em; }
  canvas { flex: 1; min-width: 0; height: 36px; color: var(--accent); }
  .stop { flex: none; width: 48px; height: 48px; border-radius: 50%; display: grid; place-items: center; background: var(--accent); color: var(--accent-ink); }
  @keyframes pulse { 50% { opacity: .35; transform: scale(.75); } }
</style>
