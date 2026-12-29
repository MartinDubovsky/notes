# Notes

Vlastné poznámky v štýle Google Keep: text, zoznamy, obrázky, zvukové nahrávky, dokumenty a ľubovoľné súbory.
Beží v jednom Docker kontajneri, funguje na mobile aj desktope, dá sa nainštalovať a používať aj bez pripojenia.

## Spustenie

Potrebuješ Docker s Compose na počítači s procesorom x86-64.

```bash
docker compose up -d --build
```

Inštalačný kód pre prvý účet je v logu:

```bash
docker compose logs notes | grep setup_code
```

Otvor http://localhost:8080, zadaj kód a vytvor si účet správcu. Ďalších ľudí pozveš v Nastaveniach, záložka Používatelia.

## Prístup z telefónu: HTTPS

Prehliadač povolí inštaláciu, nahrávanie zvuku a prácu bez pripojenia iba na adrese s HTTPS (výnimkou je `localhost`).

**S vlastnou doménou.** Doména musí smerovať na server a porty 80 a 443 musia byť dostupné z internetu. Do súboru `.env` daj

```
NOTES_DOMAIN=poznamky.example.com
```

a spusti aplikáciu spolu s Caddy, ktorý si certifikát vybaví a obnovuje sám:

```bash
docker compose -f compose.yaml -f compose.caddy.yaml up -d --build
```

**S vlastným reverzným proxy** (Traefik, nginx, Tailscale Serve…). Nasmeruj ho na `127.0.0.1:8080` a v `.env` nastav
`NOTES_PUBLIC_URL=https://…` a `NOTES_PROXY_HOPS=1`. Proxy musí pridávať hlavičku `X-Forwarded-For` a prepustiť veľké súbory
(v nginx `client_max_body_size`).

Ak aplikáciu nepotrebujú cudzí ľudia, najbezpečnejšie je nevystavovať ju do internetu a pripájať sa cez VPN.

## Inštalácia ako aplikácia

- Android, Chrome, Edge: Nastavenia → Všeobecné → Nainštalovať.
- iPhone, iPad: v Safari Zdieľať → Pridať na plochu.

## Prenos z Google Keep

1. Na [takeout.google.com](https://takeout.google.com) zruš výber všetkých služieb okrem Keep a stiahni archív vo formáte ZIP.
2. Nastavenia → Import a export → Vybrať ZIP. Rozbaľovať ho netreba.

Prenesú sa texty, zoznamy, štítky, farby, pripnutie, archív, kôš, časy a prílohy. Opakovaný import nič nezdvojí.
Pripomienky a zdieľanie Notes nemá, preto sa neprenášajú.

Export je ZIP s poznámkami v Markdowne, úplnými údajmi v JSON a všetkými prílohami. Dá sa naimportovať späť.

## Zálohy

Každý deň o 03:30 sa uloží šifrovaná záloha poznámok a príloh do zväzku `backup`. Ostáva 7 denných, 4 týždenné a 6 mesačných.

**Urob hneď po inštalácii dve veci:**

1. Nastavenia → Zálohy → Zobraziť kľúč, a kľúč si ulož do správcu hesiel. Bez neho sa záloha po strate servera nedá obnoviť.
2. Nasmeruj zálohy na iný disk alebo NAS, inak prídeš pri poruche disku o dáta aj zálohy:

```bash
sudo install -d -o 65532 -g 65532 -m 700 /mnt/nas/notes
```

a do `.env` pridaj `NOTES_BACKUP_PATH=/mnt/nas/notes`.

### Obnova

```bash
docker compose stop notes
```

Tento príkaz sa opýta na kľúč. Vlož ho, stlač Enter a Ctrl+D:

```bash
docker compose run --rm -T notes restore --replace
```

```bash
docker compose start notes
```

Vezme sa najnovšia záloha. Staršiu vyberieš pridaním jej názvu (napríklad `20261222T023000Z`) na koniec príkazu.
Pôvodné dáta sa nemažú, presunú sa do priečinka `before-restore-…` vo zväzku `data`. Na novom serveri `--replace` netreba.

## Údržba

Aktualizuj aspoň raz mesačne, aj keď sa zdrojové kódy nezmenili. Zostavenie si vždy stiahne najnovšie opravené Go.

```bash
git pull
```

```bash
docker compose up -d --build
```

S Caddy namiesto druhého príkazu, aby sa aktualizoval aj on:

```bash
docker compose -f compose.yaml -f compose.caddy.yaml pull caddy && docker compose -f compose.yaml -f compose.caddy.yaml up -d --build
```

Zabudnuté heslo správcu alebo stratený telefón s overovacou aplikáciou. Príkaz vypíše odkaz na nové heslo:

```bash
docker compose exec notes /notes reset-password MENO
```

Ostatné nastavenia sú v [.env.example](.env.example).

## Zabezpečenie

- Obraz obsahuje jediný program a nič iné: žiadny shell, balíčkovač ani systémové knižnice. Beží ako neprivilegovaný používateľ,
  s koreňom iba na čítanie, bez Linux capabilities a s jediným portom. Von sa nikdy nepripája a sieť kontajnera mu to ani nedovolí.
- Heslá: Argon2id, najmenej 12 znakov. Dvojfaktorové overenie s obnovovacími kódmi, obmedzenie pokusov, zoznam prihlásených zariadení.
- Nedá sa voľne registrovať. Prvý účet chráni kód z logu, ďalšie vznikajú jednorazovou pozvánkou.
- Prísna Content Security Policy s Trusted Types, žiadny cudzí obsah ani písma z iných serverov, ochrana pred požiadavkami z cudzích stránok.
- Odpovedá iba na vlastnej adrese z `NOTES_PUBLIC_URL`, na `localhost` a na číselných adresách. Iné doménové meno odmietne chybou 421.
- Jeden účet nemôže zahltiť server: obmedzené sú súbežné požiadavky, pamäť na spracovanie obrázkov a archívov, prílohy aj objem textu (128 MB).
- Nahrané súbory sa rozoznávajú podľa obsahu. V prehliadači sa zobrazia len bezpečné formáty, HTML a SVG sa dajú iba stiahnuť.
- Zálohy sú šifrované formátom [age](https://age-encryption.org).

Čo to nerobí: poznámky na serveri nie sú šifrované pred jeho správcom. Kto ovláda server alebo jeho disk, vie ich čítať.
Ak ti ide o krádež disku, zašifruj ho na úrovni systému. Kópia poznámok je aj v prehliadači každého prihláseného zariadenia, odhlásenie ju vymaže.
Ak stratíš telefón, odhlás ho v Nastaveniach zo zoznamu zariadení. Kópia sa zmaže, keď sa telefón najbližšie pripojí. Dovtedy ju chráni iba zámok telefónu.

## Vývoj

Go 1.27 a Node 26.

```bash
cd web && npm ci && npm run check && npm test && npm run build
```

```bash
go vet ./... && go test ./... && go build ./cmd/notes
```

Testy v prehliadači potrebujú nainštalovaný Playwright. Prvý príkaz ich pustí proti programu `./notes`, druhý proti obrazu:

```bash
node --test e2e/*.test.mjs
```

```bash
NOTES_IMAGE=notes node --test e2e/*.test.mjs
```

Návrh je v [docs/superpowers/specs](docs/superpowers/specs/2026-12-22-notes-design.md).
