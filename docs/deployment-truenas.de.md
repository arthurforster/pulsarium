# Einrichten auf TrueNAS SCALE

Mit Nginx Proxy Manager und Claude. Ersetze in allen Befehlen `/mnt/SSD/apps/pulsarium` durch deinen Pfad, `health.example.com` durch deine Domain und `8010` durch einen freien Port.

## 1. TrueNAS vorbereiten

In der TrueNAS-Shell als root:

```sh
mkdir -p /mnt/SSD/apps/pulsarium/data
chown 568:568 /mnt/SSD/apps/pulsarium/data
chmod 700 /mnt/SSD/apps/pulsarium/data
touch /mnt/SSD/apps/pulsarium/.env
chmod 600 /mnt/SSD/apps/pulsarium/.env
openssl rand -hex 32
nano /mnt/SSD/apps/pulsarium/.env
```

Der Inhalt folgt der Vorlage [`.env.example`](../.env.example). `MCP_TOKEN` ist die Ausgabe von `openssl` und das Passwort für die erste Anmeldung. Benutzer-ID und passToken (nur für Xiaomi, sonst leer lassen):

1. Im Browser bei <https://account.xiaomi.com> mit dem Mi-Fitness-Konto anmelden.
2. Entwicklerwerkzeuge öffnen (F12), dann Web-Speicher bzw. Application → Cookies → `account.xiaomi.com`.
3. Werte von `userId` und `passToken` übernehmen, jeweils in einfachen Anführungszeichen.

Der passToken ist so viel wert wie das Passwort. Nicht in Chats oder Tickets kopieren.

**Ruhende HDDs:** Auch die Docker-Logs müssen auf der SSD liegen. Sie liegen im Apps-Pool. Dieser Befehl muss den SSD-Pool zeigen:

```sh
zfs list -o name,mountpoint | grep ix-apps
```

## 2. App anlegen

1. Nur bei privatem Image: Apps → Configuration → Sign-in to a Docker registry, `ghcr.io` mit einem GitHub-Token, das `read:packages` darf.
2. Apps → Discover Apps → ⋮ → Install via YAML, Name `pulsarium`. Den Inhalt von [`compose.yaml`](../compose.yaml) einfügen und drei Stellen anpassen:

   ```yaml
   env_file: /mnt/SSD/apps/pulsarium/.env
   ports:
     - "8010:8080"
   # unter volumes:
   source: /mnt/SSD/apps/pulsarium/data
   ```

3. Prüfen:

   ```sh
   docker logs pulsarium
   docker exec pulsarium /pulsarium sync
   ```

Der erste Sync startet von selbst. Meldet der zweite Befehl `too soon` oder `already running`, ist das in Ordnung.

## 3. Nginx Proxy Manager

- Domain `health.example.com`, Schema `http`, Ziel: IP des TrueNAS, Port `8010`
- SSL: Zertifikat anfordern, Force SSL und HTTP/2 an
- **Keine Access List:** Sie nutzt denselben `Authorization`-Header wie Claude.
- Port 8010 nicht im Router freigeben, nur 443.

Test vom eigenen Rechner. Richtig ist `401`:

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://health.example.com/mcp
```

## 4. Claude

Einstellungen → Connectors → eigenen Connector hinzufügen:

- URL `https://health.example.com/mcp`
- Authentifizierung: OAuth, Client-ID und Secret leer lassen

Beim Verbinden öffnet sich die Seite des Dienstes. Einmal anmelden und **Erlauben** antippen. Verbundene Apps stehen in der Oberfläche unter **Apps mit Zugriff** und lassen sich dort trennen.

Ein Connector mit API-Schlüssel funktioniert weiter, solange der `MCP_TOKEN` in der `.env` steht. Zum Umstellen den alten entfernen und neu anlegen. Danach kann der `MCP_TOKEN` aus der `.env` gelöscht werden: Der Dienst hat ihn beim ersten Start in `data/secret` übernommen. Nach einer Änderung der `.env` die App stoppen und neu starten.

## 5. Gerät verbinden

Für jede Uhr, Waage und jedes andere Gesundheitsgerät, dessen App die Daten an Health Connect (Android) gibt, zum Beispiel Garmin, Samsung, Fitbit, Polar, Oura oder Withings. Xiaomi und Huawei laufen über das Konto. Bei Xiaomi die Marke antippen und auf der Seite von Xiaomi anmelden. Wer den passToken schon eingetragen hat, muss nichts ändern.

Die Adresse des Dienstes im Browser öffnen. Erste Anmeldung: Benutzername `admin`, Passwort ist der `MCP_TOKEN`. Danach den eigenen Namen und ein Passwort wählen, `admin` gibt es dann nicht mehr. Passwort vergessen: `docker exec pulsarium /pulsarium password`.

Die Webseite auf dem Android-Handy öffnen und die Marke antippen. Am Computer erscheint stattdessen ein QR-Code für die Kamera des Handys. Das Handy führt durch den Rest: Health Connect in der App der Uhr einschalten, die App des Dienstes laden, verbinden und den Zugriff erlauben. Danach kommen neue Werte etwa jede Stunde.

**Huawei:** Webseite auf dem Handy öffnen, Marke antippen, App laden und darin bei Huawei anmelden („Alle auswählen“, dann „Zulassen“). Ab dann holt der Dienst die Daten selbst, die App wird nicht mehr gebraucht. Nach etwa 180 Tagen ist eine neue Anmeldung nötig. Die Anmeldung klappt mit einem echten Konto, die Werte sind noch nicht mit der App verglichen.

**Familie:** oben auf der Seite das Symbol **Benutzer hinzufügen** antippen und die Angaben verschicken. Bei der ersten Anmeldung wählt jede Person ein eigenes Passwort. Sie bekommt eine eigene Seite, eigene Daten und einen eigenen Zugang für Claude. Der Besitzer sieht alle.

**Mehrere Xiaomi-Konten:** Xiaomi noch einmal antippen und die Region wählen, zum Beispiel China. Uhren und Bänder kommen an, soweit die App Mi Fitness sie zeigt.

**Waage in Xiaomi Home:** Sie braucht kein weiteres Konto und wird in jeder Region gefunden, auch in China und in einem Zuhause, das jemand anderes teilt. Dafür verbindet jeder sein eigenes Xiaomi-Konto. Gespeichert werden nur die Messungen des Kontoinhabers, die in der App ihm zugeordnet sind. Neue Waagen findet der Dienst einmal pro Woche oder sofort über **Jetzt abrufen**.

## 6. Werte prüfen

Mindestens drei Tage mit der App vergleichen:

- Schritte: Welche Quelle passt zur App?
- Schlaf: Beginn, Ende, Dauer je Phase und Zuordnung der Phasen
- Ruhepuls, höchster und niedrigster Puls
- SpO2, Stress, HRV und Atemfrequenz: Kommen sie überhaupt an?
- `status`: Sind `stream_problems` und `fields_not_stored` leer oder erklärbar?

## Betrieb

**Anmeldung bei Xiaomi oder Huawei abgelaufen:** auf der Seite neu anmelden. Für das Xiaomi-Konto aus `.env` geht auch: einen neuen passToken in `.env` eintragen, dann die App in TrueNAS stoppen und starten (`docker restart` liest `.env` nicht neu). Wurde sie nur vorübergehend abgelehnt, genügt `docker exec pulsarium /pulsarium resume`.

**Ältere Daten:** Der Dienst holt nach dem Verbinden von selbst alles, was die Cloud noch hat. Bei mehreren Jahren kann das mehr als einen Abruf brauchen. Einen Zeitraum erneut holen: `docker exec pulsarium /pulsarium sync -days 90`, höchstens 365.

**Backup:** jede Woche automatisch nach `data/backup`, für weitere Personen nach `data/people/<ID>/backup`, die letzten 4 bleiben. Sofort: `docker exec pulsarium /pulsarium backup`. Die Backups liegen auf derselben SSD. Gegen deren Ausfall hilft nur eine Kopie woanders, zum Beispiel per ZFS-Replikation.

**Wiederherstellen:** Backup prüfen mit `docker exec pulsarium /pulsarium verify /data/backup/DATEI`, App in TrueNAS stoppen, dann als root (Dateinamen anpassen):

```sh
cd /mnt/SSD/apps/pulsarium/data
mkdir alt
mv pulsarium.db* alt/
cp backup/pulsarium-20261227-073100.db pulsarium.db
chown 568:568 pulsarium.db
chmod 600 pulsarium.db
```

App starten und `status` abfragen. Danach kann `alt` weg.

**Update:** Backup anlegen, in TrueNAS die Versionsnummer im YAML ändern, speichern, `status` prüfen. Zurück geht es mit der alten Nummer und, falls nötig, dem Backup.
