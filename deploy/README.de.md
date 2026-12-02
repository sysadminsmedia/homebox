# Homebox – eigene Version: Installation, Offline-Nutzung, Backup

Diese Version von Homebox (Fork von [sysadminsmedia/homebox](https://github.com/sysadminsmedia/homebox)) bringt zusätzlich mit:

- **Offline-Modus**: Inventar durchsuchen, Boxen und Inhalte ansehen, QR-Etiketten scannen und neue Artikel samt Fotos anlegen, auch ohne Netz. Was offline angelegt wurde, wird automatisch hochgeladen, sobald wieder Netz da ist.
- **Verliehen**: an wen, seit wann, zurück bis wann. Mit Badge auf jedem Artikel, Übersicht auf der Startseite und Markierung von Überfälligem. In der Seitenleiste unter **Verleihen** alles auf einen Blick: nach Person filtern, ändern, zurückgeben oder etwas Neues verleihen.
- **Papierkorb**: Gelöschte Artikel und Lagerorte (samt Inhalt, Fotos, Wartung, Tags) bleiben 30 Tage im **Papierkorb** in der Seitenleiste und lassen sich wiederherstellen. Danach löscht Homebox sie endgültig.
- **Verschlüsseltes Backup nach OneDrive**: automatisch, mit Restore per Befehl und monatlicher **Probe-Wiederherstellung**. Status, Häufigkeit und Aufbewahrung unter **Sammlung → Werkzeuge**.
- **Liquid-Glass-Design** im Stil von iOS, hell, dunkel oder automatisch passend zum iPhone. Auswahl unter **Profil → Theme**. Wer bisher Homebox genutzt hat, behält zunächst sein altes Theme und muss einmal umstellen.
- **Schnelle Statistiken** und **Verliehen** auf der Startseite lassen sich per Tipp auf die Überschrift einklappen.
- **Für das Handy gemacht**: Tab-Leiste unten (Start, Suche, Scannen, Orte, Neu), kompakte Listenansicht, Menge per +/−, Ziehen zum Aktualisieren.
- **Umräumen**: Artikel per **Verschieben** in eine andere Box bringen (Box suchen oder ihr Etikett scannen), mit **Rückgängig**. In der Liste mehrere Artikel ankreuzen und alle auf einmal verschieben. Auf einer Box holt **Hierher holen** Artikel per Suche hinein. Funktioniert auch offline. **Meine Boxen** auf der Startseite zeigt angeheftete und zuletzt benutzte Boxen.
- **Foto zuerst**: **Neu → Mit Foto** öffnet direkt die Kamera und danach das Formular.
- **Tags vergeben**: Filter „Nur Artikel ohne Tags“ in der Suche und ein **Tag-Assistent**, der alle Artikel ohne Tag nacheinander durchgeht.
- **Doppelte vermeiden**: Beim Anlegen warnt Homebox vor ähnlichen Namen und bietet stattdessen **Menge +1** an. **Mögliche Doppelte** findet bestehende Dopplungen und führt sie zusammen (Mengen, Tags, Notizen und Fotos werden übernommen, der Rest archiviert).
- **Unsortiert**: Neue Artikel ohne Box landen im Lagerort „Unsortiert“ (einmal unter **Einsortieren** anlegen) und werden dort mit einem Tipp in ihre Box gebracht.
- **Box prüfen** (Mini-Inventur): Auf einer Box **Prüfen** antippen und jeden Artikel als da, fehlt oder woanders markieren. Fehlende bekommen den Tag **„Vermisst“** (verschwindet wieder, sobald du den Artikel verschiebst), die Box bekommt das Feld **„Zuletzt geprüft“**. Geht auch offline. Boxen, die über 6 Monate nicht geprüft wurden, meldet die Startseite; **Quittieren** schiebt die Erinnerung für diese Box um weitere 6 Monate.

---

## 1. Images bauen lassen (einmalig)

Die Images baut GitHub für dich. Auf deiner VM musst du nichts kompilieren.

1. Im Fork **github.com/Sv3n168/homebox** öffnest du **Actions** und klickst auf „I understand my workflows, go ahead and enable them“.
2. Links den Workflow **„Custom images“** wählen, dann **Run workflow** auf `main`. Danach baut er bei jedem Push auf `main` automatisch neu.
3. Die vom Original übernommenen Workflows **„Docker publish“** (drei Varianten), **„Docker Cleanup“** und **„Update Currencies“** sind für das Original gedacht. Im Fork starten sie zwar, überspringen ihre Arbeit aber und schlagen nicht fehl. „Publish Release Binaries“ läuft nur bei Versions-Tags.
   Für Updates per Workflow (Abschnitt 6) zusätzlich unter **Settings → Actions → General** ganz unten **„Allow GitHub Actions to create and approve pull requests“** anhaken.
4. Nach dem ersten Lauf erscheinen unter **Profil → Packages** die Pakete `homebox` und `homebox-backup`. Bei beiden **Package settings → Change visibility → Public** einstellen. Dann braucht Docker auf der VM keine Zugangsdaten. Der Code ist ohnehin öffentlich (AGPL).

## 2. Mit Docker Compose starten

**Vorher unbedingt eine Sicherung deiner bisherigen Homebox-Daten machen**, z. B. in Homebox selbst über *Sammlung → Werkzeuge → Export* oder als Snapshot der VM in Proxmox.

1. Auf der VM einen Ordner anlegen und die beiden Dateien aus dem Repository holen:
   ```bash
   mkdir -p ~/homebox && cd ~/homebox
   curl -fsSLO https://raw.githubusercontent.com/Sv3n168/homebox/main/deploy/docker-compose.yml
   curl -fsSL -o .env https://raw.githubusercontent.com/Sv3n168/homebox/main/deploy/stack.env.example
   chmod 600 .env
   ```
2. Die Datei `.env` ausfüllen (Docker Compose liest sie automatisch, weil sie neben der `docker-compose.yml` liegt):
   - `HBOX_AUTH_API_KEY_PEPPER`: **derselbe Wert wie in deiner bisherigen Homebox-Installation**, falls du dort einen gesetzt hattest. Sonst einen neuen zufälligen Wert (`openssl rand -hex 32`).
   - `HOMEBOX_DATA_VOLUME`: **der Name des bisherigen Daten-Volumes** (`docker volume ls`, z. B. `homebox_homebox-data`). So übernimmt die neue Installation deine vorhandenen Daten. Hattest du statt eines Volumes einen Ordner eingebunden (`/pfad:/data`), ersetze in `docker-compose.yml` bei beiden Diensten `homebox-data:/data` durch diesen Pfad.
   - `HBOX_CLIENT_IP_HEADER`: passend zu deinem Reverse-Proxy, siehe unten.
   - `BACKUP_PASSWORD` und `BACKUP_SALT`: zwei lange, zufällige Passphrasen. **Speichere beide sofort im Passwortmanager.** Ohne sie lässt sich kein Backup wiederherstellen, auch nicht von dir.
3. Die **alte Homebox-Installation stoppen** (nicht löschen, das Volume wird weiterverwendet) und die neue starten:
   ```bash
   docker compose up -d
   ```

**Die wichtigsten Befehle** (immer im Ordner mit der `docker-compose.yml`):

| Zweck | Befehl |
|---|---|
| Neue Version holen und starten | `docker compose pull && docker compose up -d` |
| Nach einer Änderung in `.env` übernehmen | `docker compose up -d` |
| Protokoll ansehen | `docker compose logs -f homebox` |
| Konsole im Backup-Container | `docker compose exec homebox-backup bash` |
| Zustand der Container | `docker compose ps` |

Ändert sich die `docker-compose.yml` im Repository, die Datei mit dem `curl`-Befehl aus Schritt 1 neu holen. Wer lieber Portainer nutzt: einen Stack aus dem Repository anlegen (Compose path `deploy/docker-compose.yml`) und den Inhalt von `stack.env.example` als Umgebungsvariablen eintragen.

Beim ersten Start passt Homebox die Datenbank automatisch an. Es kommen nur die neuen Spalten für „Verliehen“ hinzu, bestehende Daten bleiben unverändert.

### Reverse-Proxy (Caddy, Cloudflare-Tunnel)

Homebox ist auf Port `3100` der VM erreichbar, ohne HTTPS. Davor gehört ein Reverse-Proxy, der HTTPS spricht, denn **ohne `https://` gibt es keinen Offline-Modus**: Browser erlauben die dafür nötige Technik nur auf sicheren Adressen.

**Caddy im Heimnetz (mit WireGuard für unterwegs):**

```
homebox.example.com {
    reverse_proxy <VM-IP>:3100
}
```

- Caddy holt das Zertifikat selbst. Für eine Adresse, die nur im Heimnetz erreichbar ist, per DNS-Challenge.
- In der `.env` `HBOX_CLIENT_IP_HEADER=X-Forwarded-For` setzen (Standard). Caddy schreibt dort die Adresse des Besuchers hinein und verwirft, was der Besucher selbst mitschickt.
- In der `.env` `HBOX_TRUSTED_PROXIES=<Caddy-IP>` setzen, so wie Homebox Caddy sieht (mehrere mit Komma, Bereiche als CIDR, z. B. `100.64.0.0/10` für Tailscale). Nur von dort wird das Kopffeld geglaubt. Bleibt der Wert leer, glaubt Homebox jedem Gerät im Heimnetz, und das Log warnt beim Start. Kommt das Kopffeld von einer anderen Adresse, steht das einmal im Log (`client IP header ignored`): Dann passt die eingetragene Adresse nicht.
- **Port `3100` nur für Caddy öffnen.** Sonst erreicht jedes Gerät im Heimnetz Homebox am Proxy vorbei: ohne HTTPS und ohne vorgeschaltete Anmeldung. Achtung: Von Docker veröffentlichte Ports umgehen die üblichen `ufw`-/`firewalld`-Regeln derselben VM. Wirksam ist eine Regel in der Kette `DOCKER-USER`:

  ```bash
  iptables -I DOCKER-USER -p tcp -m conntrack --ctorigdstport 3100 ! --ctorigsrc <Caddy-IP> -j DROP
  ```

  `--ctorigsrc` prüft, wer die Verbindung geöffnet hat, und lässt so auch die Antworten an Caddy durch. Die Regel gilt nur bis zum Neustart; dauerhaft z. B. mit `iptables-persistent` (`netfilter-persistent save`). Ist IPv6 in Docker aktiv, braucht es dieselbe Regel mit `ip6tables`.

  Läuft Caddy auf derselben VM, reicht stattdessen `HOMEBOX_PORT=127.0.0.1:3100` in der `.env`. Homebox sieht Caddy dann nicht als `127.0.0.1`, sondern als Gateway des Docker-Netzes: `HBOX_TRUSTED_PROXIES` auf diese Adresse setzen (`docker network inspect homebox_default`, Feld `Gateway`, z. B. `172.18.0.1`). Die Adresse, die Homebox tatsächlich sieht, steht auch in der Logzeile `client IP header ignored` (`peer`).

**Cloudflare-Tunnel:** Ziel des Tunnels ist `http://<VM-IP>:3100`, `HBOX_CLIENT_IP_HEADER=CF-Connecting-IP` und `HBOX_TRUSTED_PROXIES=<Adresse von cloudflared>`. Hängt cloudflared in einem eigenen Docker-Netzwerk, kannst du Homebox dort einhängen und den Port weglassen:

```yaml
services:
  homebox:
    networks: [default, cloudflared]
    # ports: entfernen
networks:
  cloudflared:
    external: true   # Name des Netzwerks, in dem cloudflared hängt
```

Im Tunnel ist das Ziel dann `http://homebox:7745`.

### Sicherheit der Anmeldeseite

Schon eingebaut:

- **Login-Bremse:** Nach 5 falschen Passwörtern in einer Minute muss man warten, erst 10 Sekunden, dann jeweils doppelt so lange, bis 5 Minuten. Solange weiter probiert wird, bleibt es bei 5 Minuten pro Versuch. Die Anmeldeseite zeigt dann „Zu viele Fehlversuche …“. Bereits angemeldete Geräte sind nicht betroffen.
- **Pro Besucher:** Die Bremse gilt für die Adresse des Besuchers, die der Reverse-Proxy in `HBOX_CLIENT_IP_HEADER` mitgibt (siehe oben). Ein Angreifer sperrt also nicht euch aus. Der Wert muss zum Proxy passen: Ein Kopffeld, das der Proxy nicht selbst setzt, könnte jeder Besucher fälschen. Ohne Proxy `HBOX_CLIENT_IP_HEADER=` (leer) setzen.
- **HTTPS:** Über den Proxy bekommen die Anmelde-Cookies das Merkmal `Secure` und der Browser die Anweisung (HSTS), die Seite nur noch per HTTPS zu öffnen.
- Registrierung ist aus (`HBOX_ALLOW_REGISTRATION=false`), neue Konten nur per Einladung.

Empfohlen:

1. **Gute Passwörter** für alle Konten. Die Bremse macht Raten langsam, ein starkes Passwort macht es aussichtslos.
2. **Nicht offen ins Internet:** nur im Heimnetz und per VPN (WireGuard) erreichbar machen, oder eine Anmeldung vorschalten (Punkt 3). Ist Homebox über einen Cloudflare-Tunnel öffentlich, dort zusätzlich unter **Security → WAF → Rate limiting rules** eine Regel für `/api/v1/users/login` anlegen (z. B. 10 Anfragen pro Minute pro IP) und **„Always Use HTTPS“** einschalten.
3. **Vorgeschaltete Anmeldung (Authelia hinter Caddy, Cloudflare Access o. Ä.):** Die App kommt damit zurecht, auch als Home-Bildschirm-App. Läuft diese Anmeldung ab, passiert Folgendes:
   - Öffnest du in der App etwas, lädt sie neu und zeigt den Login der vorgeschalteten Anmeldung. Danach geht es normal weiter.
   - Tippst du gerade etwas ein oder ist ein Dialog offen, lädt sie nicht von selbst neu. Stattdessen erscheint der Hinweis **„Die Anmeldung ist abgelaufen“** mit dem Knopf **„Neu anmelden“**, damit deine Eingabe nicht verloren geht.
   - **Vor dem Keller mit Netz öffnen:** Ohne Netz kannst du dich nicht neu anmelden. Die App läuft offline weiter und merkt sich Änderungen, hochgeladen werden sie aber erst nach der neuen Anmeldung. Eine lange Sitzungsdauer erspart dir das.
   - Die Anmeldung gehört in die **Homebox-App vom Home-Bildschirm**, nicht in Safari: Auf dem iPhone haben beide getrennte Speicher.

## 3. Auf dem iPhone einrichten (Offline-Modus)

1. Homebox in **Safari** über die `https://`-Adresse des Reverse-Proxys öffnen (unterwegs mit eingeschaltetem VPN).
2. Beim Anmelden **„Angemeldet bleiben“** anhaken. Sonst läuft die Sitzung ab und du müsstest dich im Keller neu anmelden, was ohne Netz nicht geht.
3. **Teilen → Zum Home-Bildschirm**. Ab jetzt Homebox **immer über dieses Icon** öffnen.
4. Einmal mit Netz öffnen und **geöffnet lassen**, bis das Wolken-Symbol oben rechts einen Haken zeigt. Vorher lädt die App zwei Dinge: ihre eigenen Dateien (mehrere hundert, ohne sie startet sie im Keller gar nicht) und die Kopie deines Inventars. Ein Tipp auf das Symbol zeigt den Stand: **„Die App startet auch ohne Netz“** und die Anzahl der offline verfügbaren Einträge. Steht dort „wird vorbereitet“, die App noch offen lassen. Nach jedem Update der App wiederholt sich das einmal. Danach hält sich die Kopie bei jedem Öffnen mit Netz automatisch aktuell.

**Im Keller:** App über das Icon öffnen. Unter der Kopfzeile erscheint eine schmale Zeile „Offline · Stand …“. Du kannst stöbern, suchen, Boxen öffnen und neue Artikel anlegen, auch mit Fotos. Neue Artikel tragen das Badge **„Nicht synchronisiert“**, bis sie hochgeladen sind. Das passiert automatisch, sobald wieder Netz da ist. Die Zahl am Wolken-Symbol zeigt, wie viel noch wartet.

**QR-Codes:** Scanne mit dem **Scannen-Knopf unten in der Homebox-App**, **nicht mit der Kamera-App**. Die Kamera-App öffnet Links in Safari. Safari hat auf dem iPhone einen eigenen Speicher, getrennt von der Home-Bildschirm-App, und kennt die Offline-Kopie nicht. Der Scanner in der App öffnet die Box direkt, auch offline.

**Was offline geht:** Neben dem Anlegen auch **Verschieben**, **Menge ändern**, **Tags vergeben** und **Boxen prüfen**. Hat jemand anderes denselben Artikel inzwischen woanders hingelegt, gewinnt die letzte Änderung.

**Was offline nicht geht:** Bestehende Artikel sonst bearbeiten, verleihen oder löschen. Diese Aktionen sind ohne Netz gesperrt (mit Hinweis), damit sich keine widersprüchlichen Änderungen aufstauen. Fotos werden für alle Artikel als Vorschaubild offline gespeichert, Originalbilder und PDFs nur, wenn du sie einmal online geöffnet hast.

Android (Chrome) funktioniert genauso: Menü **⋮ → App installieren**.

## 4. Backup nach OneDrive einrichten (einmalig)

Die Backups werden **auf deiner VM verschlüsselt**, bevor sie hochgeladen werden. In OneDrive liegen nur unlesbare Dateien mit verschlüsselten Namen. Microsoft kann also weder die Inhalte noch die Dateinamen lesen. Gesichert wird alles: die Datenbank (als konsistente Kopie im laufenden Betrieb), alle Fotos und alle Anhänge.

### OneDrive verbinden

Dazu brauchst du kurz einen PC mit Browser.

1. **Am PC:** rclone von https://rclone.org/downloads/ laden und entpacken. Im Ordner ein Terminal öffnen und ausführen:
   ```
   rclone authorize "onedrive"
   ```
   Im Browser mit deinem Microsoft-Konto anmelden. Das Terminal gibt danach einen Text aus, der mit `{"access_token":` beginnt. Den **ganzen** Text kopieren.
2. **Auf der VM** die Konsole des Backup-Containers öffnen (`docker compose exec homebox-backup bash`), dann:
   ```
   rclone config
   ```
   - `n` (new remote), Name: **`onedrive`**
   - Storage: `onedrive` eintippen
   - `client_id`, `client_secret`: Enter (leer lassen)
   - region: `1` (Microsoft Cloud Global)
   - Advanced config: `n`
   - „Use web browser to automatically authenticate?“: **`n`**
   - Bei `config_token>` den kopierten Text vom PC einfügen
   - Typ: `1` (OneDrive Personal or Business), dann dein Laufwerk auswählen und mit `y` bestätigen
   - `q` zum Beenden
3. In derselben Konsole prüfen und das erste Backup sofort machen:
   ```
   hb-backup check
   hb-backup backup
   hb-backup verify latest
   ```
   `verify` lädt das Backup herunter, entschlüsselt es und prüft die Datenbank, ohne etwas zu verändern.

Danach läuft das Backup **jede Nacht um 3:30 Uhr** (`BACKUP_SCHEDULE`). Auf der VM liegen zusätzlich die letzten 3 für einen schnellen Restore. Die Protokolle zeigt `docker compose logs homebox-backup`.

### Status und Einstellungen in Homebox

Unter **Sammlung → Werkzeuge → Sicherung & Wiederherstellung** zeigt Homebox im Abschnitt „Verschlüsseltes Backup nach OneDrive“:

- **Letztes Backup**: grün, wenn es geklappt hat; rot mit Grund, wenn es fehlgeschlagen ist; gelb, wenn schon länger keins mehr gelaufen ist.
- **Probe-Wiederherstellung**: Am 1. jedes Monats um 4:15 Uhr lädt der Backup-Container das neueste Backup aus OneDrive, entschlüsselt und entpackt es und prüft Datenbank und Fotos. Deine laufenden Daten bleiben dabei unberührt. Von Hand: `hb-backup verify latest --remote`.
- **Einstellungen**: wie oft gesichert wird (täglich, alle 2, 3 oder 7 Tage) und nach wie vielen Monaten alte Backups gelöscht werden. Gilt ab dem nächsten nächtlichen Lauf. Die 10 neuesten Backups bleiben immer erhalten, auch wenn sie älter sind. So gehen keine verloren, falls die Sicherung einmal länger ausfällt.

Zusätzlich steht der Container in `docker compose ps` auf **unhealthy**, wenn ein Backup oder eine Probe-Wiederherstellung fehlgeschlagen ist oder länger keine Sicherung gelaufen ist. In der Konsole zeigt `hb-backup status` dasselbe.

Wenn du gewarnt werden willst, falls die Backups ausbleiben: kostenlos auf https://healthchecks.io einen Check anlegen (Zeitraum 1 Tag) und dessen URL als `BACKUP_HEALTHCHECK_URL` eintragen.

## 5. Wiederherstellen

**Aus einem Backup zurückspielen:**

1. Homebox stoppen: `docker compose stop homebox`.
2. In der Konsole des Backup-Containers (`docker compose exec homebox-backup bash`):
   ```
   hb-backup list                  # alle Backups anzeigen
   hb-backup restore latest --yes  # oder: hb-backup restore homebox-20261013-013000.tar.gz --yes
   ```
3. Homebox starten: `docker compose start homebox`.

Die bisherigen Daten werden nicht gelöscht. Sie landen in `/data/.pre-restore-<Zeitpunkt>` im Volume und können gelöscht werden, wenn alles passt. Läuft Homebox noch, verweigert der Restore den Start.

**Wenn die VM komplett weg ist:** Neue VM aufsetzen, Homebox wie in Abschnitt 2 einrichten, mit **denselben** `BACKUP_PASSWORD` und `BACKUP_SALT` aus dem Passwortmanager. OneDrive wie in Abschnitt 4 verbinden. Dann wie oben `homebox` stoppen, `hb-backup restore latest --yes` ausführen und `homebox` wieder starten.

## 6. Updates vom Original übernehmen

Die eigenen Änderungen liegen in deinem Fork. Neue Versionen des Originals kommen geprüft als Pull Request, damit nichts Ungetestetes auf deinem Server landet:

1. Wenn du ein Update möchtest: **Actions → Upstream sync → Run workflow**. Der Workflow läuft nur, wenn du ihn startest. Er führt das Original im Zweig `upstream-sync` mit deinen Änderungen zusammen, erzeugt den Datenbank-Code neu und prüft Backend (Build, Tests) und Frontend (Lint, Tests der eigenen Funktionen, Build).
2. Klappt alles, öffnet er einen Pull Request **„Update vom Original (…)“** und startet darauf **Fork CI**. Das sind alle Tests, auch die Klicktests deiner eigenen Funktionen (Verleihen, Box prüfen, Verschieben, Lagerorte, Offline, Logo). Gibt es Konflikte, legt er stattdessen ein Issue mit den betroffenen Dateien an. Dann Claude bitten, den Merge zu machen.
3. Erst mergen, wenn Fork CI grün ist. Dann baut „Custom images“ neu, und du holst die neue Version auf der VM mit `docker compose pull && docker compose up -d`.

**Bitte nicht** auf GitHub **Sync fork → Update branch** klicken: Das schreibt das Original ungeprüft direkt auf `main`, und mit dem nächsten `docker compose pull` läuft es auf deinem Server.

**Sicherung vor jedem Update (automatisch):** Bringt eine neue Version Änderungen an der Datenbank mit, legt Homebox selbst direkt davor eine Kopie der Datenbank an: `/data/.pre-migration/homebox-<Zeitpunkt in UTC>.db`, die letzten 3 bleiben. Dafür ist kein anderer Container nötig. Klappt die Kopie nicht, steht eine Warnung im Log, und Homebox startet trotzdem normal. Fotos und Anhänge ändert ein Update nicht, sie stecken im normalen Backup. Die Kopien landen nicht im OneDrive-Backup.

**Zurück zur vorigen Version:**
1. Jedes Image gibt es zusätzlich mit festem Tag `sha-<7 Zeichen des Commits>` (Profil → Packages → homebox). Den Stand von vor dem Update heraussuchen.
2. Homebox stoppen (`docker compose stop homebox`). In der Konsole des Backup-Containers `hb-backup snapshots` ausführen. Die Kopie mit der Uhrzeit des Updates ist die richtige.
3. `hb-backup restore-snapshot <Name> --yes` (oder `latest`). Die aktuelle Datenbank wird nicht gelöscht, sondern nach `/data/.pre-restore-<Zeitpunkt>` verschoben.
4. In der `.env` `HOMEBOX_IMAGE=ghcr.io/sv3n168/homebox:sha-xxxxxxx` setzen und mit `docker compose up -d` starten. Später für Updates wieder entfernen.

Reicht das nicht (etwa wenn auch Fotos betroffen sind), wie in Abschnitt 5 ein ganzes Backup zurückspielen.

**Hinweis für eigene Datenbankänderungen:** Homebox spielt auch Migrationen des Originals ein, deren Datum vor einer eigenen Migration liegt (sonst würde der Start nach einem Update abbrechen).
