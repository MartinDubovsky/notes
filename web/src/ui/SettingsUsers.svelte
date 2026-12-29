<script lang="ts">
  import { slide } from 'svelte/transition'
  import { call } from '../lib/api'
  import { app } from '../lib/app.svelte'
  import { lang, t, whenFull } from '../lib/i18n.svelte'
  import type { User } from '../lib/types'
  import { size } from '../lib/util'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  interface Link { id: string; userId?: string; username?: string; expiresAt: number }
  let users = $state.raw<User[]>([])
  let links = $state.raw<Link[]>([])
  let fresh = $state.raw<{ url: string; reset: boolean }>()

  async function load() {
    try {
      const r = await call<{ users: User[]; links: Link[] }>('GET', '/api/admin/users')
      users = r.users
      links = r.links
    } catch (err) {
      app.fail(err)
    }
  }
  void load()

  async function act(f: () => Promise<unknown>) {
    try {
      await f()
    } catch (err) {
      app.fail(err)
    }
    await load()
  }
  const invite = () => act(async () => (fresh = { url: (await call<{ url: string }>('POST', '/api/admin/invites')).url, reset: false }))
  const reset = (u: User) => act(async () => {
    const password = await app.askPassword(`${t('resetPassword')}: ${u.username}`, t('continue'))
    if (password !== false) fresh = { url: (await call<{ url: string }>('POST', `/api/admin/users/${u.id}/reset`, { password })).url, reset: true }
  })
  const block = (u: User) => act(() => call('POST', `/api/admin/users/${u.id}/disabled`, { disabled: !u.disabled }))
  const remove = (u: User) => act(async () => {
    const password = await app.askPassword(t('deleteUserAsk', { name: u.username }), t('deleteUser'), true)
    if (password !== false) await call('POST', `/api/admin/users/${u.id}/delete`, { password })
  })
  const copy = () => navigator.clipboard.writeText(fresh!.url).then(() => app.toast(t('copied')), () => {})
</script>

<section>
  <h3>{t('tabUsers')}</h3>
  <ul class="rows">
    {#each users as u (u.id)}
      <li transition:slide={{ duration: 180 }}>
        <Icon name="user" />
        <span>{u.username}{#if u.id === app.user?.id}&nbsp;({t('you')}){/if}<small>{[u.admin && t('admin'), u.disabled && t('disabled'), u.totp && '2FA', size(u.usage, lang())].filter(Boolean).join(', ')}</small></span>
        {#if u.id !== app.user?.id}
          <Menu icon="more" label={t('more')}>
            {#snippet children(close)}
              <div class="menu">
                <button onclick={() => (close(), reset(u))}>{t('resetPassword')}</button>
                <button onclick={() => (close(), block(u))}>{t(u.disabled ? 'enable' : 'disable')}</button>
                <button onclick={() => (close(), remove(u))}>{t('deleteUser')}</button>
              </div>
            {/snippet}
          </Menu>
        {/if}
      </li>
    {/each}
  </ul>
  <button class="btn primary" onclick={invite}><Icon name="plus" size={20} />{t('invite')}</button>
  {#if fresh}
    <div class="fresh" in:slide>
      <p>{t(fresh.reset ? 'resetLink' : 'inviteLink')}</p>
      <code>{fresh.url}</code>
      <button class="btn" onclick={copy}><Icon name="copy" size={20} />{t('copy')}</button>
    </div>
  {/if}
</section>
{#if links.length}
  <section>
    <h3>{t('openLinks')}</h3>
    <ul class="rows">
      {#each links as l (l.id)}
        <li transition:slide={{ duration: 180 }}>
          <Icon name="link" />
          <span>{l.userId ? t('linkReset', { name: l.username ?? '' }) : t('linkInvite')}<small>{t('expires', { when: whenFull(l.expiresAt) })}</small></span>
          <button class="icon-btn" aria-label={t('revoke')} title={t('revoke')} onclick={() => act(() => call('DELETE', `/api/admin/links/${l.id}`))}><Icon name="close" /></button>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .fresh { display: grid; gap: .6rem; justify-items: start; width: 100%; }
  .menu button { display: block; width: 100%; text-align: left; min-height: 42px; padding: .4rem .9rem; border-radius: 10px; }
  .menu button:hover { background: var(--hover); }
</style>
