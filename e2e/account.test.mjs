import assert from 'node:assert/strict'
import { createHmac } from 'node:crypto'
import { test } from 'node:test'
import { card, device, PASSWORD, setup, signIn, stage, step, synced, write } from './harness.mjs'

function totp(secret, step = 0) {
  const bits = [...secret.replace(/\s/g, '')].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('')
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)))
  const msg = Buffer.alloc(8)
  msg.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + step))
  const h = createHmac('sha1', key).update(msg).digest()
  return String((h.readUInt32BE(h[19] & 15) & 0x7fffffff) % 1e6).padStart(6, '0')
}

test('accounts', async (t) => {
  const { server, browser } = await stage(t)
  const page = await device(browser)
  await setup(page, server)
  await write(page, 'Tajná', 'len moja')
  await synced(page)
  const security = async () => {
    await page.goto(server.url + '/#/settings')
    await page.getByRole('tab', { name: 'Zabezpečenie' }).click()
  }

  await step('an invited person sees only their own notes', async () => {
    await page.goto(server.url + '/#/settings')
    await page.getByRole('tab', { name: 'Používatelia' }).click()
    await page.getByRole('button', { name: 'Pozvať' }).click()
    const link = await page.locator('.fresh code').textContent()
    const guest = await device(browser)
    await guest.goto(link)
    await guest.getByLabel('Používateľské meno').fill('eva')
    await guest.getByLabel('Heslo', { exact: true }).fill('krátke')
    await guest.getByRole('button', { name: 'Vytvoriť účet' }).click()
    await guest.getByText('Heslo musí mať aspoň 12 znakov.').waitFor()
    await guest.getByLabel('Heslo', { exact: true }).fill(PASSWORD)
    await guest.getByRole('button', { name: 'Vytvoriť účet' }).click()
    await guest.getByText('Zatiaľ prázdny stôl').waitFor()
    await guest.goto(server.url + '/#/settings')
    await guest.getByRole('tab', { name: 'Všeobecné' }).waitFor()
    assert.equal(await guest.getByRole('tab', { name: 'Používatelia' }).count(), 0)
    const again = await device(browser)
    await again.goto(link)
    await again.getByText('Odkaz už neplatí', { exact: false }).waitFor()
    assert.deepEqual(guest.problems, [])
  })

  let codes
  await step('second factor: scan, sign in, recovery code once', async () => {
    await security()
    await page.getByRole('button', { name: 'Zapnúť' }).click()
    await page.getByLabel('Potvrď heslom').fill(PASSWORD)
    await page.getByRole('button', { name: 'Pokračovať' }).click()
    await page.waitForFunction(() => document.querySelector('.setup img')?.naturalWidth > 0)
    const secret = await page.locator('.setup code').textContent()
    await page.getByLabel('Kód z aplikácie').fill(totp(secret))
    await page.getByRole('button', { name: 'Potvrdiť' }).click()
    await page.locator('.codes code span').first().waitFor()
    codes = await page.locator('.codes code span').allTextContents()
    assert.equal(codes.length, 10)

    const other = await device(browser)
    await signIn(other, server)
    await other.getByLabel('Kód z aplikácie').fill(totp(secret, 1)) // the code used above must not work twice
    await other.getByRole('button', { name: 'Prihlásiť sa' }).click()
    await card(other, 'Tajná').waitFor()

    for (const works of [true, false]) {
      const third = await device(browser)
      await signIn(third, server)
      await third.getByLabel('Kód z aplikácie').fill(codes[0])
      await third.getByRole('button', { name: 'Prihlásiť sa' }).click()
      await (works ? card(third, 'Tajná') : third.getByText('Kód nesedí alebo už bol použitý.')).waitFor()
    }
  })

  await step('signing out clears the device', async () => {
    await page.goto(server.url + '/#/settings')
    await page.getByRole('tab', { name: 'Všeobecné' }).click()
    await page.getByRole('button', { name: /Odhlásiť sa/ }).click()
    await page.getByRole('button', { name: 'Prihlásiť sa' }).waitFor()
    assert.deepEqual(await page.evaluate(async () => (await indexedDB.databases()).map((d) => d.name).filter((n) => n.startsWith('notes-'))), [])
    assert.equal(await page.evaluate(async () => (await caches.has('notes-media')) && (await (await caches.open('notes-media')).keys()).length > 0), false)
  })

  await step('a lost second factor is reset on the server', async () => {
    const { code, out } = await server.cli(['reset-password', 'martin'])
    assert.equal(code, 0, out)
    const link = out.match(/http\S+/)[0]
    const lost = await device(browser)
    await lost.goto(link)
    await lost.getByLabel('Nové heslo').fill('iné dlhé heslo 123')
    await lost.getByRole('button', { name: /heslo/i }).last().click()
    await card(lost, 'Tajná').waitFor()
  })

  assert.deepEqual(page.problems, [])
})
