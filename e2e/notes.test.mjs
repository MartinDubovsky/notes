import assert from 'node:assert/strict'
import { test } from 'node:test'
import { card, device, done, openCard, setup, stage, step, synced, write } from './harness.mjs'

test('writing and arranging notes', async (t) => {
  const { server, browser } = await stage(t)
  const page = await device(browser)
  await setup(page, server)

  await step('a text note survives a reload', async () => {
    await write(page, 'Wifi', 'Sieť: Chalupa <b>5G</b> https://example.com/a?b=1.')
    await synced(page)
    await page.reload()
    await card(page, 'Wifi').getByText('<b>5G</b>').waitFor() // shown as text, never as markup
    assert.equal(await card(page, 'Wifi').getByRole('link').getAttribute('href'), 'https://example.com/a?b=1')
  })

  await step('a list: Enter adds, Backspace joins, ticks move down', async () => {
    await page.keyboard.press('l')
    await page.getByLabel('Názov').fill('Nákup')
    await page.keyboard.press('Enter')
    for (const x of ['mlieko', 'chlieb', 'maslo']) {
      await page.keyboard.type(x)
      await page.keyboard.press('Enter')
    }
    await page.keyboard.press('Backspace')
    const items = page.getByRole('dialog').locator('li textarea')
    assert.deepEqual(await items.evaluateAll((e) => e.map((x) => x.value)), ['mlieko', 'chlieb', 'maslo'])
    await page.getByRole('checkbox', { name: 'chlieb' }).click()
    await page.getByRole('button', { name: '1 hotová položka' }).waitFor()
    await page.waitForFunction(() => [...document.querySelectorAll('dialog li textarea')].map((x) => x.value).join() === 'mlieko,maslo,chlieb')
    await done(page)
    await card(page, 'Nákup').getByRole('checkbox', { name: 'mlieko' }).click()
    await card(page, 'Nákup').getByText('2 hotové položky').waitFor()
  })

  await step('several lines pasted into a list become items', async () => {
    await openCard(page, 'Nákup')
    await page.getByRole('button', { name: 'Pridať položku' }).click()
    await page.evaluate(() => navigator.clipboard.writeText('- hrušky\n- jablká\n[x] slivky'))
    await page.keyboard.press('Control+v')
    await page.waitForFunction(() => document.querySelectorAll('dialog li textarea').length === 6)
    await done(page)
    await card(page, 'Nákup').getByText('slivky').waitFor()
  })

  await step('items move by dragging the handle', async () => {
    await openCard(page, 'Nákup')
    const grips = page.locator('dialog .open .grip')
    const last = await grips.last().boundingBox()
    const first = await grips.first().boundingBox()
    await page.waitForTimeout(400)
    await page.mouse.move(last.x + 8, last.y + 12)
    await page.mouse.down()
    for (let i = 1; i <= 12; i++) {
      await page.mouse.move(last.x + 8, last.y + 12 + ((first.y - last.y) * i) / 12)
      await page.waitForTimeout(50)
    }
    await page.mouse.up()
    assert.equal(await page.locator('dialog .open li textarea').first().inputValue(), 'slivky')
    await done(page)
  })

  await step('labels, colour, filters and search', async () => {
    await openCard(page, 'Wifi')
    await page.getByRole('dialog').getByRole('button', { name: 'Štítky' }).click()
    await page.getByLabel('Nájsť alebo pridať štítok').fill('Chata')
    await page.keyboard.press('Enter')
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').getByRole('button', { name: 'Farba' }).click()
    await page.getByRole('button', { name: 'Modrá' }).click()
    await page.keyboard.press('Escape')
    await done(page)
    await page.getByRole('navigation').getByRole('button', { name: 'Chata' }).click()
    await card(page, 'Wifi').waitFor()
    assert.equal(await page.locator('article').count(), 1)
    await page.getByRole('navigation').getByRole('button', { name: 'Poznámky' }).click()
    await card(page, 'Nákup').waitFor()
    await page.keyboard.press('/')
    await page.keyboard.type('siet chalupa') // no accents, any order
    await card(page, 'Nákup').waitFor({ state: 'detached' })
    await card(page, 'Wifi').waitFor()
    await page.keyboard.press('Escape')
    await page.getByRole('group', { name: 'Hľadať v poznámkach' }).getByRole('button', { name: 'Zoznamy' }).click()
    await card(page, 'Wifi').waitFor({ state: 'detached' })
    await page.getByRole('group', { name: 'Hľadať v poznámkach' }).getByRole('button', { name: 'Zoznamy' }).click()
  })

  await step('pin, archive with undo, trash and restore', async () => {
    await card(page, 'Wifi').hover()
    await card(page, 'Wifi').getByRole('button', { name: 'Pripnúť' }).click()
    await page.getByRole('region', { name: 'Pripnuté' }).getByRole('button', { name: 'Wifi' }).waitFor()
    await page.getByRole('region', { name: 'Ostatné' }).getByRole('button', { name: 'Wifi' }).waitFor({ state: 'detached' }) // fades out
    await card(page, 'Wifi').hover()
    await card(page, 'Wifi').getByRole('button', { name: 'Archivovať' }).click()
    await page.getByRole('button', { name: 'Späť' }).click()
    await card(page, 'Wifi').waitFor()
    await card(page, 'Nákup').locator('.cover').focus()
    await page.keyboard.press('#')
    await card(page, 'Nákup').waitFor({ state: 'detached' })
    await page.getByRole('navigation').getByRole('button', { name: 'Kôš' }).click()
    await openCard(page, 'Nákup')
    assert.equal(await page.getByLabel('Názov').getAttribute('readonly'), '')
    await page.getByRole('dialog').getByRole('button', { name: 'Obnoviť' }).click()
    await page.getByText('Kôš je prázdny').waitFor()
    await page.getByRole('navigation').getByRole('button', { name: 'Poznámky' }).click()
    await card(page, 'Nákup').waitFor()
  })

  await step('an empty new note leaves nothing behind', async () => {
    const before = await page.locator('article').count()
    await page.getByRole('button', { name: 'Napíš poznámku…' }).click()
    await page.getByRole('dialog').waitFor()
    await page.keyboard.press('Escape')
    await page.locator('dialog').waitFor({ state: 'detached' })
    await page.waitForTimeout(400)
    assert.equal(await page.locator('article').count(), before)
  })

  await step('cards move by dragging', async () => {
    await write(page, 'Prvá', 'a')
    await write(page, 'Druhá', 'b')
    await page.waitForTimeout(500)
    const order = () => page.locator('section[aria-label="Ostatné"] article h3').evaluateAll((e) => e.map((x) => [x.textContent, x.getBoundingClientRect()]).sort((a, b) => a[1].top - b[1].top || a[1].left - b[1].left).map((x) => x[0]))
    assert.deepEqual((await order()).slice(0, 2), ['Druhá', 'Prvá'])
    const [a, b] = [await card(page, 'Prvá').boundingBox(), await card(page, 'Druhá').boundingBox()]
    await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2)
    await page.mouse.down()
    for (let i = 1; i <= 12; i++) {
      await page.mouse.move(a.x + a.width / 2 + ((b.x - a.x) * i) / 12, a.y + a.height / 2 + ((b.y - a.y) * i) / 12)
      await page.waitForTimeout(40)
    }
    await page.mouse.up()
    await page.waitForTimeout(500)
    assert.deepEqual((await order()).slice(0, 2), ['Prvá', 'Druhá'])
    await synced(page)
    await page.reload()
    await card(page, 'Prvá').waitFor()
    await page.waitForTimeout(400)
    assert.deepEqual((await order()).slice(0, 2), ['Prvá', 'Druhá'])
  })

  assert.deepEqual(page.problems, [])
})
