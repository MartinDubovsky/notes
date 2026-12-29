import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import { card, device, picture, setup, stage, step, synced, zip } from './harness.mjs'

const keep = (o) => JSON.stringify({ color: 'DEFAULT', isTrashed: false, isPinned: false, isArchived: false, textContent: '', title: '', userEditedTimestampUsec: 1700000000000000, createdTimestampUsec: 1690000000000000, ...o })

test('import, export, backup, restore', async (t) => {
  const { server, browser } = await stage(t)
  const page = await device(browser)
  await setup(page, server)
  const tab = async (name) => {
    await page.goto(server.url + '/#/settings')
    await page.getByRole('tab', { name }).click()
  }
  const importZip = async (buffer) => {
    const [choose] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Vybrať ZIP' }).click()])
    await choose.setFiles({ name: 'takeout.zip', mimeType: 'application/zip', buffer })
    await page.getByText('Import je hotový').waitFor()
    return page.locator('.report dl').innerText()
  }

  const takeout = zip({
    'Takeout/Keep/Recept.json': keep({ title: 'Recept', textContent: 'múka a voda', color: 'YELLOW', isPinned: true, labels: [{ name: 'Kuchyňa' }] }),
    'Takeout/Keep/Zoznam.json': keep({ title: 'Zoznam', listContent: [{ text: 'jedna', isChecked: false }, { text: 'dva', isChecked: true }] }),
    'Takeout/Keep/Foto.json': keep({ title: 'Foto', attachments: [{ filePath: 'abc.jpeg', mimetype: 'image/jpeg' }] }),
    'Takeout/Keep/abc.jpg': await picture(page),
    'Takeout/Keep/Labels.txt': 'Kuchyňa\n',
  })

  await step('Google Keep, twice', async () => {
    await tab('Import a export')
    assert.match(await importZip(takeout), /Nové poznámky\s+3\s+Prílohy\s+1\s+Nové štítky\s+1/)
    assert.match(await importZip(takeout), /Nové poznámky\s+0[^]*Už existovali\s+3/)
    await page.getByRole('button', { name: 'Zavrieť' }).click()
    await page.getByRole('region', { name: 'Pripnuté' }).getByText('múka a voda').waitFor()
    await card(page, 'Zoznam').getByText('1 hotová položka').waitFor()
    await page.waitForFunction(() => document.querySelector('article img')?.naturalWidth > 0)
    assert.equal(await page.locator('article').count(), 3)
  })

  let exported
  await step('export', async () => {
    await synced(page)
    await tab('Import a export')
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: /Stiahnuť/ }).click()])
    exported = await readFile(await download.path())
    assert.equal(exported.subarray(0, 2).toString(), 'PK')
    assert.match(download.suggestedFilename(), /\.zip$/)
  })

  let key
  await step('backup and its key', async () => {
    await tab('Zálohy')
    await page.getByRole('button', { name: 'Zálohovať teraz' }).click()
    await page.getByText('Záloha je hotová').waitFor()
    await page.getByRole('button', { name: 'Zobraziť kľúč' }).click()
    await page.getByLabel('Potvrď heslom').fill('zelený traktor na lúke')
    await page.getByRole('dialog').last().getByRole('button', { name: 'Zobraziť kľúč' }).click()
    key = await page.locator('.panel code').textContent()
    assert.match(key, /^AGE-SECRET-KEY-1/)
  })

  await step('restore after a loss', async () => {
    await page.getByRole('button', { name: 'Zavrieť' }).click()
    for (const name of ['Recept', 'Zoznam']) {
      await card(page, name).locator('.cover').focus()
      await page.keyboard.press('#')
      await card(page, name).waitFor({ state: 'detached' })
    }
    await synced(page)
    assert.notEqual((await server.cli(['restore', '--replace'], key)).code, 0, 'must refuse while the server runs')
    await server.pause()
    assert.notEqual((await server.cli(['restore'], key)).code, 0, 'must not overwrite existing data')
    const wrong = await server.cli(['restore', '--replace'], 'AGE-SECRET-KEY-1QQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQ')
    assert.notEqual(wrong.code, 0)
    const right = await server.cli(['restore', '--replace'], key)
    assert.equal(right.code, 0, right.out)
    await server.run()
    const fresh = await device(browser)
    await fresh.goto(server.url)
    await fresh.getByLabel('Používateľské meno').fill('martin')
    await fresh.getByLabel('Heslo', { exact: true }).fill('zelený traktor na lúke')
    await fresh.getByRole('button', { name: 'Prihlásiť sa' }).click()
    await card(fresh, 'Recept').waitFor()
    await card(fresh, 'Zoznam').waitFor()
    await fresh.waitForFunction(() => document.querySelector('article img')?.naturalWidth > 0)
  })

  assert.deepEqual(page.problems, [])
})
