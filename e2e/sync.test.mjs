import assert from 'node:assert/strict'
import { test } from 'node:test'
import { card, device, done, openCard, setup, signIn, stage, step, synced, write } from './harness.mjs'

test('two devices', async (t) => {
  const { server, browser } = await stage(t)
  const [a, b] = [await device(browser), await device(browser)]
  await setup(a, server)
  await write(a, 'Spoločná', 'pôvodný text')
  await synced(a)
  await signIn(b, server)
  await card(b, 'Spoločná').waitFor()
  const refresh = (p) => p.evaluate(() => dispatchEvent(new Event('focus')))

  await step('offline edits are sent later', async () => {
    await a.context().setOffline(true)
    await write(a, 'Z lietadla', 'bez signálu')
    await a.getByRole('button', { name: /^Offline/ }).waitFor()
    await a.context().setOffline(false)
    await synced(a)
    await refresh(b)
    await card(b, 'Z lietadla').waitFor()
  })

  await step('the same note changed on both keeps both versions', async () => {
    await a.context().setOffline(true)
    for (const [p, text] of [[a, 'verzia A'], [b, 'verzia B']]) {
      await openCard(p, 'Spoločná')
      await p.getByLabel('Poznámka', { exact: true }).fill(text)
      await done(p)
    }
    await synced(b)
    await a.context().setOffline(false)
    await a.getByText('Obe verzie ostali uložené', { exact: false }).waitFor()
    await synced(a)
    await refresh(b)
    for (const p of [a, b]) {
      await p.locator('article').getByText('verzia A').waitFor()
      await p.locator('article').getByText('verzia B').waitFor()
    }
  })

  await step('changes to different parts merge', async () => {
    await write(a, 'Zlúčenie', 'telo')
    await synced(a)
    await refresh(b)
    await card(b, 'Zlúčenie').waitFor()
    await a.context().setOffline(true)
    await openCard(a, 'Zlúčenie')
    await a.getByLabel('Poznámka', { exact: true }).fill('nové telo')
    await done(a)
    await openCard(b, 'Zlúčenie')
    await b.getByLabel('Názov').fill('Zlúčené')
    await done(b)
    await synced(b)
    await a.context().setOffline(false)
    await card(a, 'Zlúčené').getByText('nové telo').waitFor()
  })

  await step('signing a lost device out removes its copy of the notes', async () => {
    const lost = await device(browser)
    await signIn(lost, server)
    await card(lost, 'Zlúčené').waitFor()
    await synced(lost)
    const names = () => lost.evaluate(async () => (await indexedDB.databases()).map((d) => d.name))
    assert.equal((await names()).length, 1)
    const id = await lost.evaluate(async () => (await (await fetch('/api/sessions')).json()).find((s) => s.current).id)
    assert.equal(await a.evaluate(async (id) => (await fetch(`/api/sessions/${id}`, { method: 'DELETE' })).status, id), 200)
    await refresh(lost)
    await lost.getByRole('button', { name: 'Prihlásiť sa' }).waitFor()
    for (let i = 0; i < 30 && (await names()).length; i++) await lost.waitForTimeout(100)
    assert.deepEqual(await names(), [])
    assert.deepEqual(lost.problems, [])
    await lost.context().close()
  })

  await step('an ended session keeps unsent edits until the next sign-in', async () => {
    await b.context().setOffline(true)
    await write(b, 'Čaká', 'na prihlásenie')
    await a.goto(server.url + '/#/settings')
    await a.getByRole('tab', { name: 'Zabezpečenie' }).click()
    await a.getByRole('button', { name: 'Odhlásiť', exact: true }).first().click()
    await a.waitForFunction(() => document.querySelectorAll('.panel .rows li').length === 1)
    await a.getByRole('button', { name: 'Zavrieť' }).click()
    await b.context().setOffline(false)
    await b.getByRole('button', { name: 'Prihlásiť sa' }).waitFor()
    await signIn(b, server)
    await card(b, 'Čaká').waitFor()
    await synced(b)
    await refresh(a)
    await card(a, 'Čaká').waitFor()
  })

  await step('a stopped server is no obstacle', async () => {
    await server.pause()
    await write(a, 'Počas výpadku', 'x')
    await server.run()
    await a.getByRole('button', { name: /Offline|Synchron/ }).first().click()
    await synced(a)
    await refresh(b)
    await card(b, 'Počas výpadku').waitFor()
  })

  assert.deepEqual([...a.problems, ...b.problems], [])
})
