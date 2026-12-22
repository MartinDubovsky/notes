import assert from 'node:assert/strict'
import { test } from 'node:test'
import { card, device, done, openCard, picture, setup, stage, step, synced, write } from './harness.mjs'

test('attachments', async (t) => {
  const { server, browser } = await stage(t, { NOTES_MAX_UPLOAD_MB: '1' })
  const page = await device(browser)
  await setup(page, server)

  await step('pictures: from the desk, large view, thumbnail', async () => {
    const [choose] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Poznámka s obrázkom' }).click()])
    const image = await picture(page)
    await choose.setFiles([
      { name: 'prvá.jpg', mimeType: 'image/jpeg', buffer: image },
      { name: 'druhá.jpg', mimeType: 'image/jpeg', buffer: image },
    ])
    await page.getByLabel('Názov').fill('Fotky')
    await page.getByRole('button', { name: 'Otvoriť: prvá.jpg' }).click()
    await page.getByRole('dialog', { name: 'prvá.jpg' }).waitFor()
    await page.keyboard.press('ArrowRight')
    await page.getByRole('dialog', { name: 'druhá.jpg' }).waitFor()
    await page.keyboard.press('Escape')
    await done(page)
    await synced(page)
    await page.reload()
    await page.waitForFunction(() => [...document.querySelectorAll('article img')].filter((i) => i.naturalWidth > 0 && i.src.includes('thumb')).length === 2)
  })

  await step('a page and a drawing with a script never run', async () => {
    await write(page, 'Súbory', 'x')
    await openCard(page, 'Súbory')
    const [choose] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Pridať súbor' }).click()])
    const evil = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>')
    await choose.setFiles([
      { name: 'evil.svg', mimeType: 'image/svg+xml', buffer: evil },
      { name: 'evil.html', mimeType: 'text/html', buffer: Buffer.from('<script>alert(1)</script>') },
    ])
    await done(page)
    await synced(page)
    await openCard(page, 'Súbory')
    for (const name of ['evil.svg', 'evil.html']) {
      const href = await page.getByRole('link', { name: `Stiahnuť: ${name}` }).getAttribute('href')
      for (const url of [href, href.replace('?download', ''), href.replace('?download', '?thumb')]) {
        const r = await page.evaluate(async (u) => fetch(u, { cache: 'reload' }).then((x) => [x.status, x.headers.get('content-type'), x.headers.get('content-disposition'), x.headers.get('content-security-policy')]), url)
        if (r[0] !== 200) continue
        assert.equal(r[1], 'application/octet-stream')
        assert.match(r[2], /^attachment/)
        assert.match(r[3], /sandbox/)
      }
    }
    await done(page)
  })

  await step('a file over the limit is refused and the note stays', async () => {
    await openCard(page, 'Súbory')
    const [choose] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Pridať súbor' }).click()])
    await choose.setFiles({ name: 'velky.bin', mimeType: 'application/octet-stream', buffer: Buffer.alloc(1.2 * 1024 * 1024) })
    await page.getByText(/velky\.bin.*(veľk|MB)/).first().waitFor()
    await done(page)
    await card(page, 'Súbory').waitFor()
  })

  await step('a recording is saved and plays', async () => {
    await page.getByRole('button', { name: 'Nahrať zvuk' }).first().click()
    await page.getByRole('group', { name: 'Nahráva sa' }).waitFor()
    await page.waitForTimeout(2300)
    await page.getByRole('button', { name: 'Ukončiť a uložiť' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Prehrať' }).waitFor()
    await page.getByLabel('Názov').fill('Hlas')
    await done(page)
    await synced(page)
    await page.reload()
    await card(page, 'Hlas').getByRole('button', { name: 'Prehrať' }).click()
    await page.waitForFunction(() => [...document.querySelectorAll('audio')].some((a) => a.currentTime > 0.2))
  })

  await step('a removed picture disappears', async () => {
    await openCard(page, 'Fotky')
    await page.getByRole('button', { name: 'Otvoriť: prvá.jpg' }).click()
    await page.getByRole('dialog', { name: 'prvá.jpg' }).getByRole('button', { name: 'Odstrániť prílohu' }).click()
    await page.getByRole('dialog', { name: 'druhá.jpg' }).waitFor()
    await page.keyboard.press('Escape')
    await done(page)
    await page.waitForFunction(() => document.querySelectorAll('article img').length === 1)
  })

  assert.deepEqual(page.problems, [])
})
