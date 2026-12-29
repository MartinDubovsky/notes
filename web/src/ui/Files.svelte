<script lang="ts">
  import { slide } from 'svelte/transition'
  import { app, type Attachment } from '../lib/app.svelte'
  import { errorText, lang, t } from '../lib/i18n.svelte'
  import { ApiError } from '../lib/api'
  import { size } from '../lib/util'
  import AudioPlayer from './AudioPlayer.svelte'
  import Icon from './Icon.svelte'

  /** Everything attached to a note except its pictures. */
  let { files, readonly }: { files: Attachment[]; readonly: boolean } = $props()
</script>

{#if files.length}
  <ul>
    {#each files as f (f.id)}
      <li transition:slide={{ duration: 200 }}>
        {#if f.kind === 'video'}
          <!-- svelte-ignore a11y_media_has_caption -->
          <video src={f.src} controls preload="metadata" playsinline></video>
        {/if}
        <div class="row">
          {#if f.kind === 'audio'}
            <AudioPlayer file={f} />
          {:else}
            <span class="badge">{f.name.includes('.') ? f.name.split('.').pop()!.slice(0, 4) : '?'}</span>
            <span class="name"><b>{f.name}</b><small>{size(f.size, lang())}</small></span>
          {/if}
          {#if f.pending}
            <span class="wait" title={f.error ? errorText(new ApiError(1, f.error)) : t('waiting')}>
              {#if f.error}<Icon name="warn" />{:else}{Math.round((app.progress[f.id] ?? 0) * 100)} %{/if}
            </span>
          {/if}
          <a class="icon-btn" href={f.pending ? f.src : `${f.src}?download`} download={f.name} aria-label="{t('download')}: {f.name}" title={t('download')}><Icon name="download" /></a>
          {#if !readonly}<button type="button" class="icon-btn" aria-label="{t('removeFile')}: {f.name}" title={t('removeFile')} onclick={() => app.detach(f.id)}><Icon name="close" /></button>{/if}
        </div>
        {#if f.error}
          <p class="error">{errorText(new ApiError(1, f.error))} <button type="button" onclick={() => app.retryUploads()}>{t('retry')}</button></p>
        {/if}
      </li>
    {/each}
  </ul>
{/if}

<style>
  ul { display: grid; gap: .5rem; }
  li { background: var(--hover); border-radius: 12px; padding: .45rem .4rem .45rem .7rem; min-width: 0; }
  .row { display: flex; align-items: center; gap: .3rem; }
  .badge { flex: none; width: 42px; height: 42px; border-radius: 10px; display: grid; place-items: center; background: var(--ink); color: var(--bg); font-size: .72rem; font-weight: 700; text-transform: uppercase; }
  .name { flex: 1; min-width: 0; padding-left: .5rem; display: grid; line-height: 1.3; }
  b { font-weight: 550; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small, .wait { color: var(--muted); font-size: .85rem; font-variant-numeric: tabular-nums; }
  video { width: 100%; max-height: 50vh; border-radius: 8px; margin-bottom: .4rem; background: #000; }
  .error { color: var(--accent); font-size: .9rem; padding: .3rem 0; }
  .error button { font-weight: 700; text-decoration: underline; }
</style>
