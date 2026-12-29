import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { test } from 'node:test'
import { card, device, setup, stage, step, synced } from './harness.mjs'

const { devices } = createRequire(import.meta.url)('playwright')

test('phone and installation', async (t) => {
  const { server, browser } = await stage(t)
  const page = await device(browser, devices['Pixel 7'])
  await setup(page, server)
  const cdp = await page.context().newCDPSession(page)
  const touch = (type, x, y) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x, y }] })
  const add = async (title) => {
    await page.getByRole('button', { name: 'Nová poznámka' }).tap()
    await page.getByLabel('Názov').fill(title)
    await page.getByRole('dialog').getByRole('button', { name: 'Zavrieť' }).tap()
    await page.locator('dialog').waitFor({ state: 'detached' })
    await page.waitForTimeout(450)
  }

  await step('the back button closes a note', async () => {
    await add('Prvá')
    await card(page, 'Prvá').locator('.cover').tap()
    await page.getByRole('dialog').waitFor()
    await page.goBack()
    await page.locator('dialog').waitFor({ state: 'detached' })
    await card(page, 'Prvá').waitFor()
  })

  await step('a swipe archives, a vertical drag does not', async () => {
    await add('Druhá')
    const b = await card(page, 'Druhá').boundingBox()
    const [x, y] = [b.x + 20, b.y + b.height / 2]
    await touch('touchStart', x, y)
    for (let i = 1; i <= 10; i++) await touch('touchMove', x + 2, y + i * 12)
    await touch('touchEnd')
    await page.waitForTimeout(300)
    assert.equal(await card(page, 'Druhá').count(), 1)
    await touch('touchStart', x, y)
    for (let i = 1; i <= 12; i++) {
      await touch('touchMove', x + i * 14, y)
      await page.waitForTimeout(12)
    }
    await touch('touchEnd')
    await page.getByText('Poznámka je v archíve').waitFor()
    await card(page, 'Druhá').waitFor({ state: 'detached' })
  })

  await step('nothing is wider than the screen', async () => {
    for (const hash of ['/', '/archive', '/trash', '/settings']) {
      await page.goto(`${server.url}/#${hash}`)
      await page.waitForTimeout(250)
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), hash)
    }
    await page.goto(`${server.url}/#/`)
  })

  await step('installable, and starts without a connection', async () => {
    await synced(page)
    const { errors } = await cdp.send('Page.getAppManifest')
    assert.deepEqual(errors, [])
    const { installabilityErrors } = await cdp.send('Page.getInstallabilityErrors')
    assert.deepEqual(installabilityErrors.filter((e) => e.errorId !== 'in-incognito'), [])
    await page.evaluate(() => navigator.serviceWorker.ready)
    await page.context().setOffline(true)
    await page.reload()
    await card(page, 'Prvá').waitFor()
    await page.context().setOffline(false)
  })

  await step('strict headers', async () => {
    const r = await page.request.get(server.url)
    const csp = r.headers()['content-security-policy']
    assert.match(csp, /default-src 'none'/)
    assert.match(csp, /require-trusted-types-for 'script'/)
    assert.doesNotMatch(csp, /unsafe/)
  })

  assert.deepEqual(page.problems, [])
})
