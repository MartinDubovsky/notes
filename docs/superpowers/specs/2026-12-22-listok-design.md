# Lístok – návrh vlastnej aplikácie na poznámky

Stav: schválené v konverzácii 22. 12. 2026.

## Zámer

Vlastná náhrada Google Keep: poznámky pod vlastnou kontrolou, s pohodlím Keepu,
v jednom Docker kontajneri (linux/amd64), použiteľná na mobile aj desktope.

## Ciele

- Text, zoznamy, obrázky, zvukové poznámky, dokumenty a ľubovoľné súbory.
- Štítky, farby, pripnutie, archív, kôš (30 dní), presúvanie, hľadanie.
- Import z Google Takeout (ZIP), export do ZIP (Markdown + JSON + prílohy), ktorý sa dá naimportovať späť.
- Účty s pozvánkami, voliteľné 2FA, správa zariadení.
- Denná šifrovaná záloha s rotáciou a obnovou jedným príkazom.
- Inštalovateľná PWA, čítanie aj úpravy offline.
- Plynulé animácie, svetlý a tmavý režim, slovenčina a angličtina.

## Mimo rozsahu

Zdieľanie medzi účtami, pripomienky, kreslenie, formátovaný text, OCR, natívne aplikácie.

## Čo by bolo zlyhaním

Strata poznámky pri konflikte alebo výpadku siete; záloha, ktorá sa nedá obnoviť;
nahraný súbor, ktorý sa spustí ako stránka; otvorená registrácia na internete.

## Zvažované prístupy

1. **Server vie čítať poznámky** – obnova hesla, jednoduchý import/export. Kto ovládne server, dostane sa k obsahu. **Vybrané používateľom.**
2. **Šifrovanie na zariadení (E2EE)** – server nevidí nič, ale strata hesla a kľúča znamená stratu dát.

Technika (moje rozhodnutie): jeden statický program v Go so SQLite a vstavaným webom vo Svelte.
Node/Python backend by do obrazu priniesol interpret a stovky balíkov; samostatná databáza ďalší kontajner a port.

## Pravidlá správania

- **Synchronizácia.** Zariadenie drží všetky poznámky v IndexedDB a hľadá v nich lokálne. Zmeny idú do fronty.
  Každá poznámka má `rev`; ak server medzitým dostal inú verziu, lokálna sa uloží ako kópia označená ako konflikt.
- **Účty.** Prvý účet sa vytvorí len s kódom z logu kontajnera a je správca. Ďalší len cez jednorazovú pozvánku.
  Správca vie vystaviť odkaz na obnovu hesla. Každý vidí iba svoje poznámky, aj správca (cez aplikáciu).
- **Heslá a relácie.** Argon2id, najmenej 12 znakov, obmedzenie pokusov podľa IP aj účtu, voliteľné TOTP
  s obnovovacími kódmi, `__Host-` cookie (Secure, HttpOnly, SameSite=Strict), v databáze len hash tokenu.
  Citlivé zmeny žiadajú heslo znova.
- **Súbory.** Typ sa určuje z obsahu. Vložene sa zobrazujú len známe obrázky, zvuk a video, ostatné sa iba sťahuje.
  Odpovede so súbormi majú vlastné CSP so sandboxom.
- **Web.** Prísne CSP bez inline skriptov a bez cudzích domén, Trusted Types, ochrana pred cross-origin požiadavkami.
- **Zálohy.** Snímka databázy denne, prílohy sa ukladajú raz (sú nemenné), všetko šifrované cez `age`.
  Rotácia 7 denných, 4 týždenné, 6 mesačných. Správca vidí stav a upozornenie, ak je záloha na tom istom disku.
- **Kontajner.** `FROM scratch`, bez roota, koreň len na čítanie, bez capabilities, jeden port, žiadne odchádzajúce spojenia.
- **HTTPS** je nutné pre inštaláciu a mikrofón: vlastná proxy alebo pribalený variant s Caddy.

## Vzhľad

Vlastná identita, nie kópia Keepu: papierové lístky, pripnutá poznámka má zahnutý roh. Karta sa rozvinie do editora.
Na mobile spodná lišta a gestá (potiahnutie = archív, podržanie = presun), na desktope bočný panel a skratky.
Rešpektuje sa `prefers-reduced-motion`.
