# EEBUS Heat Pump Bridge

[English installation guide](docs/install.en.md)

[![CI](https://github.com/Xerolux/eebus-heatpump-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Xerolux/eebus-heatpump-bridge/actions/workflows/ci.yml) · [MIT](LICENSE) · [Diskussionen](https://github.com/Xerolux/eebus-heatpump-bridge/discussions) · [IDM Heatpump](https://github.com/Xerolux/idm-heatpump-hass)

Die lokale Bridge verbindet die iDM-Leistungsmessung mit einem Energiemanagementsystem. ITPCM plant den Verbrauch anhand von Tarifen. Mit [LPC](docs/lpc.md) lässt sich eine Leistungsbegrenzung für §14a-Szenarien im Simulator testen.

> [!WARNING]
> Nur im isolierten Testnetz mit einem Test-Energy-Guard koppeln. Der optionale Modus `lpc_control` kann die Wärmepumpe über Home Assistant begrenzen und den Verdichter stoppen. Er ist standardmäßig aus. Keine geprüfte §14a-Lösung.

Die aktuelle Version startet im Beobachtungsmodus mit einem Simulator. Sie erfasst periodisch einen konfigurierten Leistungswert und schreibt strukturierte Diagnosemeldungen nach stdout.

## So sieht die Bridge in Home Assistant aus

[Alle fünf Screenshots vergrößern](https://xerolux.github.io/eebus-heatpump-bridge/#bilder) · [Einrichtung](site/screenshots/setup.png) · [Handy](site/screenshots/mobile.png) · [Lesemodus](site/screenshots/local.png) · [14-Tage-Verlauf](site/screenshots/journal.png)

Die App zeigt hier **Beispieldaten**. Die gemessenen 4.090 W liegen 890 W über der Testgrenze. Im Beobachtungsmodus sendet die Bridge keinen Steuerbefehl.

[![EEBUS Bridge mit Leistungskurve, SHIP-Verbindung und simulierter Grenze von 3.200 W](site/screenshots/dashboard.png)](https://xerolux.github.io/eebus-heatpump-bridge/#bilder)

<details>
<summary>Einrichtung und Verlauf direkt auf GitHub ansehen</summary>

### Anlage einrichten

![Betriebsart Nur beobachten mit leeren Zugangsfeldern](site/screenshots/setup.png)

### Signale und Eingriffe

Dieses separate Beispiel zeigt Anfragen und bestätigte Änderungen. Eine angenommene Anfrage allein belegt keinen Eingriff.

![Beispiel für bestätigte Begrenzungen, Verlängerungen und Freigaben](site/screenshots/journal.png)

</details>

## Was zeigt die Übersicht?

Oben stehen die elektrische Leistung, der Zeitpunkt und die Betriebsart. Im lokalen Lesemodus ist keine SHIP-Verbindung nötig. Erst mit zwei frischen Messungen erscheint die Leistungskurve. Sie zeigt bis zu zehn Minuten aus dem geöffneten Browser. Beim Neuladen beginnt sie von vorn. Eine Datenlücke ist kein Messwert von 0 W.

Unter **Signale und Eingriffe → 14 Tage ansehen** stehen Anfragen, Begrenzungen, Verlängerungen und Freigaben. Der Beobachtungsmodus simuliert Grenzen. Nur Bestätigungen der separaten Steuerschnittstelle zählen als Eingriffe. Unter **Kopplung** stehen die Gerätekennungen. **Technik und Wartung** enthält Zertifikat, Protokoll und die Aktionen für Schlüssel und Stopp.

## Wo sind die Einstellungen?

In Home Assistant die Weboberfläche der App öffnen. Unter **Anlage einrichten → Betrieb** zwischen Suche, lokalem Lesen, Beobachten und experimenteller Steuerung wählen. Der Supervisor-Konfigurationsreiter bleibt leer. Im lokalen Lesemodus ist keine SHIP-Kopplung nötig. Für eine Kopplung den SKI des Partners prüfen. Erst die Steuerung benötigt einen separaten Steuerschlüssel.

**Netzsignale haben Vorrang.** Ab 0.0.7 sendet ein lokaler Stopp keinen Freigabebefehl. Die verbleibende HA-Laufzeit gilt weiter. Ohne Erneuerung versucht HA nach fünf Minuten die Freigabe. Für Schutz beim Neuladen iDM Heatpump ab 0.41.1 verwenden. Die Bridge ist ein Laborprojekt ohne Nachweis der Netzkonformität.

## Umzug der Live-Prognose

Ab 0.0.6 beendet die Bridge die Prognoseberechnung auch bei bestehenden Installationen. SHIP, SPINE, LPC und Schlüsselwechsel bleiben getrennt. Alte Wetterdaten im 14-Tage-Rückblick rechtzeitig über „Alte Prognosen exportieren“ sichern. Die Datei enthält private Messwerte.

Den [iDM Predictive Advisor](https://xerolux.github.io/idm-heatpump-hass/docs/de/configuration/#idm-predictive-advisor) ab iDM Heatpump 0.41.1 separat aktivieren und die bisherige Prognosefreigabe entziehen. Frühes Experiment, standardmäßig aus. Nur Beobachtung. Die neue Funktion benötigt keine Bridge.

## Home Assistant App

Im App-Store das Repository `https://github.com/Xerolux/eebus-heatpump-bridge` hinzufügen. [Einrichtung, Zertifikate und Testbetrieb](addon/DOCS.md). Die Suche schreibt keine Register. Jede Anlage braucht einen eigenen SHIP-Port und eine separat bestätigte Gegenstelle. Nach einem Neustart die experimentelle Steuerung bewusst neu einrichten.

## 0.0.8 · Vorabversion für das Labor

[Download und Prüfsummen](https://github.com/Xerolux/eebus-heatpump-bridge/releases/tag/v0.0.8) · [Projektseite](https://xerolux.github.io/eebus-heatpump-bridge/) · [Änderungen](CHANGELOG.md)

Für Linux x86-64 das Paket `amd64`, für 64-Bit-ARM das Paket `arm64` und jeweils `SHA256SUMS` herunterladen. Im Downloadverzeichnis ausführen, bei ARM64 den Namen anpassen.

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf eebus-heatpump-bridge-0.0.8-linux-amd64.tar.gz
cd eebus-heatpump-bridge-0.0.8-linux-amd64
./bridge -config config.example.yaml -once
```

Nur bei erfolgreicher Prüfsumme fortfahren. Erwartet wird eine simulierte Messung von 1500 W. Das Paket läuft als eigener Prozess. Eine Installation über den Home Assistant App Store ist nicht enthalten. Die lokale API für iDM-Messwerte setzt eine kompatible Gegenstelle voraus. Für die HA-Standardinstallation den [HA-Lesezugriff](docs/install.en.md) verwenden. Netzwerk-PIN und Fachmanncode gehören weder in die Bridge noch in die Konfiguration.

## Experimentelle Automatik für Register 4108

Ab [IDM Heatpump 0.40.1](https://github.com/Xerolux/idm-heatpump-hass/releases/tag/v0.40.1) beide Berechtigungen getrennt freigeben. Direkte HTTPS-Verbindung, feste Client-IP und zwei Schlüssel verwenden. Erst im Beobachtungsmodus testen. Für die [Automatik](docs/lpc.md#experimental-automatic-control-of-register-4108) zusätzlich `mode: lpc_control` und `experimental_4108.enabled: true` setzen. Ohne Untergrenze muss der Wattwert exakt übereinstimmen. Den optionalen Bereich auf beiden Seiten gleich konfigurieren.

Bei Heartbeat-Ausfall kann die aktive Grenze während der Failsafe-Zeit bestehen bleiben. Bei unterbrochener Kommunikation ist keine automatische Rückstellung garantiert. Bei unklarem Zustand Bridge stoppen, Steuerzugriff widerrufen und Register 4108 am Regler prüfen. Keine automatische Steuerung im Auslieferungszustand.

## LPC mit iDM-Messwerten prüfen

Im [Beobachtungsmodus für LPC](docs/lpc.md#compare-a-trial-ceiling-with-idm-observations) vergleicht die Bridge eine Testvorgabe mit neuen iDM-Messwerten. Bei 4.090 W Messwert und 3.200 W Vorgabe zeigt sie 890 W Überschreitung. Den Schlüssel liest sie bei jeder Anfrage neu. Bei einem Fehler wird der Vergleich ungültig. Die Bridge schreibt keine Register.

Der [HA-Labortest](lab/README.md) prüft zusätzlich Rücklesen, Wiederholung und Freigabe mit einem lokalen Modbus-Testserver. Er benötigt keine echte Wärmepumpe.

## LPC-Status

Die optionale [JSON-Statusdatei](docs/lpc.md) zeigt den letzten Heartbeat, das wirksame Limit und die Frist. Im Simulator und im Beobachtungsmodus gilt `simulated: true`. Bei automatischer Steuerung zeigt `register_4108` den letzten Bestätigungsstand. Home Assistant darf die Datei im Testsystem nur lesen. Bei mehr als fünf Sekunden alten Daten ist der Zustand unbekannt.

[Hardwaretest am Navigator 10](docs/lpc.md#navigator-10-field-observation) · Bei 1 kW stoppte der Verdichter. Nach Rücknahme lief er rund elf Minuten später wieder an. Der Test erfolgte direkt per Modbus, unabhängig von der Bridge. Für die Beobachtung werden keine Fachmanncodes benötigt.

## Start

Einmalige Beobachtung mit Go 1.26.12 oder neuer:

```sh
go run ./cmd/bridge -config config.example.yaml -once
```

Dauerbetrieb im Container:

```sh
docker compose up --build
```

Einmaliger Container-Test:

```sh
docker compose run --rm --build bridge -once
```

Die Beispielkonfiguration liefert 1500 W alle 10 Sekunden. Im lokalen Betrieb kann eine eigene YAML-Datei über `-config` angegeben werden. Der Container nutzt die mitgelieferte Beispielkonfiguration und startet ohne Netzwerk.

## SHIP/SPINE im lokalen Netz

Die optionale Sektion `eebus` in der YAML-Datei aktiviert SHIP und SPINE im Dauerbetrieb. Der Container aus dem Beispiel bleibt im netzlosen Simulatormodus. Für den LAN-Test den Dienst lokal starten.

1. Die Beispielkonfiguration nach `.local/bridge.yaml` kopieren und die Sektion `eebus` aktivieren. Das Verzeichnis für `identity_file` muss existieren und beschreibbar sein. Für jede Bridge eine eigene `plant_id` verwenden.
2. Mit `go run ./cmd/bridge -config .local/bridge.yaml` starten. Der Dienst legt beim ersten Start eine PEM-Datei mit Zertifikat und privatem Schlüssel an und meldet die lokale SKI als `ship started`. Die Datei für Neustarts aufbewahren und privat halten.
3. Die SKI des HEMS über dessen vertrauenswürdige Geräteanzeige ermitteln, in `peer_ski` eintragen und die Bridge neu starten. Auf dem HEMS die SKI der Bridge freigeben. Ein leerer `peer_ski` erlaubt Discovery. Vertrauen wird ausschließlich durch den manuell konfigurierten Eintrag vergeben und beim Start wiederhergestellt.
4. In den Logs auf `ship connected` und `spine entity discovered` achten. `interfaces` begrenzt die mDNS-Schnittstellen. Der SHIP-Stack öffnet den TCP-Port auf allen lokalen Adressen.

## Anreiztabellen und Planung

Mit `eebus.itpcm` und einer konfigurierten CEM-SKI registriert die Bridge die Pflichtszenarien 1, 2 und 4 des Energy Consumer. Sie stellt Verhandlungsoptionen und Tabellenbeschränkungen bereit, verarbeitet Anreiztabellen im freigegebenen Schreibfenster und stellt den verbindlichen Leistungsplan über SPINE als TimeSeries in W bereit. Die Beispielzeiten von 30 s und 10 s sind lokale Konfigurationswerte in ganzen Sekunden.

Für die Simulation können unter `simulator` die Werte `shift_w` und `storage_quarters` ergänzt werden. Ein Speicherquantum entspricht `shift_w × 15 Minuten` elektrischer Energie. Der Optimierer darf Energie innerhalb des 24-Stunden-Plans vorziehen, wahrt die Speichergrenzen und erhält den Tagesenergiebedarf. Der Simulator folgt dem veröffentlichten Profil und kehrt nach dessen Ablauf zur Ausgangsleistung zurück. Das Modell setzt konstanten Wärmebedarf und idealisierten verlustfreien Speicher voraus.

Optional speichert `eebus.itpcm.plan_history_file` veröffentlichte Pläne zeilenweise als JSON. Jeder Eintrag enthält Anlagen-ID, UTC-Zeit, Leistungsprofil und prognostizierte Energie in kWh. Die Datei wird privat angelegt und bei Neustart fortgeschrieben. Sie dient der Auswertung. Nach einem Neustart handelt die Bridge einen aktuellen Plan aus. Ein Fehler beim späteren Schreiben des Journals erscheint im Log.

## Home Assistant im Beobachtungsmodus

Den `simulator`-Block durch den auskommentierten `home_assistant`-Block aus der Beispielkonfiguration ersetzen. Eine eigene Leistungsentität in W oder kW und die Datei mit dem HA-Token eintragen. Die Bridge nutzt den lesenden State-Endpunkt und verwendet den Zeitstempel der Zustandsmeldung. Dieser Zeitstempel allein belegt die Aktualität an der Wärmepumpe nicht. Dieser Betriebsmodus liefert eine konstante Baseline aus der jüngsten Leistungsbeobachtung. Er führt keine Regelbefehle aus. [Home Assistant REST API](https://contributors.home-assistant.io/core/internals/rest-api/)

## Lokale Verifikation

```sh
go test -race ./...
go vet ./...
docker compose run --rm --build bridge -once
```

Die automatisierten Tests verwenden lokale SPINE-Datensätze, einen simulierten Anlagenzustand und einen lokalen HTTP-Testserver. Der separate Transporttest mit zwei Endpunkten desselben Go-Stacks benötigt eine Multicast-Schnittstelle und lässt sich mit `EEBUS_TEST_INTERFACE=eth0 go test -count=1 ./internal/eebus -run TestSHIPReconnect` starten.

## Stand und Grenzen

Die [Protokollmatrix](docs/protocol-mapping.md) dokumentiert die Normzuordnung und den Implementierungsstand. Die [IDM-Fähigkeitsmatrix](docs/capability-matrix.md) nennt die offenen anlagenspezifischen Nachweise. Der Bedienweg für den lokalen Dienst und der Docker-Build sind vorhanden. Für einen schreibenden IDM-Betrieb fehlen bestätigte Grenzwerte, Ablaufverhalten und eine sichere Rücknahmesemantik. Die Gegenstellenabnahme mit unabhängigem HEMS und die Prüfung der Daten an einer realen IDM-Anlage stehen aus. Die Bridge ist ein Entwicklungsstand.

## IDM-Schlüssel im Labor

> Für den Beobachtungsmodus nur den **Leseschlüssel** verwenden. Der Steuerschlüssel ist der getrennten Automatik vorbehalten. Die lokale Schnittstelle wurde mit [HA-PR #749](https://github.com/Xerolux/idm-heatpump-hass/pull/749) in den Entwicklungszweig übernommen. Die stabile HA-Integration 0.38.0 enthält diesen Menüpunkt nicht. Verwende dort [Home Assistant im Beobachtungsmodus](#home-assistant-im-beobachtungsmodus). Ein Fachmanncode oder eine Netzwerk-PIN ersetzt weder den HA-Token noch den iDM-Schlüssel.

Nur für Testinstallationen mit dieser Schnittstelle gilt der folgende Ablauf.

In der IDM-Integration unter **Konfigurieren → Experimentell · EEBUS lesen** den angezeigten Schlüssel und die Anlagen-ID übernehmen. Zum Aktivieren oder Ersetzen des Schlüssels das Kontrollkästchen aktivieren und speichern. Zum Widerrufen ohne Häkchen speichern. Pro Anlage und Berechtigung gibt es einen eigenen Schlüssel.

Den Schlüssel in einer privaten Datei ablegen und `idm_bridge` als einzige Datenquelle in der Bridge-YAML konfigurieren. Die Schlüsseldatei und die Anlagen-ID aus dem Einstellungsdialog verwenden. Die Bridge liest den elektrischen Leistungswert. Der Leseschlüssel erlaubt auch den Abruf konfigurierter Strompreise. Im LAN ist HTTPS erforderlich. HTTP ist für die lokale Loopback-Verbindung vorgesehen.

## ITPCM-Test-HEMS

`cmd/itpcm-test-hems` ist eine separate Gegenstelle für den Simulator. Sie bindet und abonniert die SPINE-Features, wartet auf die Tabellenanfrage, schreibt einen synthetischen Tarif mit zwei Preisfenstern und prüft den zurückgegebenen 24-Stunden-Plan auf lückenlose Slots und die erwartete mittlere Leistung.

Der automatisierte LAN-Test richtet beide Identitäten temporär ein und verbindet das Test-HEMS mit der Bridge über SHIP:

```sh
EEBUS_TEST_INTERFACE=eth0 go test -v -count=1 ./internal/eebus -run '^TestITPCMTestCEM$'
```

Für den Start als separates Programm zuerst mit `mkdir -p .local` einen privaten Ablageort vorbereiten und die SKI des Test-HEMS ermitteln:

```sh
go run ./cmd/itpcm-test-hems -identity .local/test-hems.pem
```

Die SKI als `eebus.peer_ski` in der Simulator-Konfiguration der Bridge eintragen und `eebus.itpcm` aktivieren. Die Bridge auf Port 4712 starten und die im Log gemeldete Bridge-SKI im folgenden Befehl einsetzen:

```sh
go run ./cmd/itpcm-test-hems -identity .local/test-hems.pem -bridge-ski BRIDGE_SKI -port 4713 -expect-watts 1500
```

Beide Prozesse können mit `eebus.interfaces` bzw. `-interface` dieselbe Multicast-Schnittstelle verwenden. Das Test-HEMS verwendet den gleichen Enbility-Stack wie die Bridge. Der Test belegt den Nachrichtenaustausch auf dem Netzwerk mit dieser Gegenstelle. Die Abnahme mit einem anderen SHIP/SPINE-Stack steht aus.


## 14 Tage im Rückblick

Über „14 Tage ansehen“ einen Tag und einen Ereignistyp auswählen. Die Stundenleiste zeigt die Ortszeit des Browsers. Alte Prognosen stehen nur bei vorhandenen Daten im Archiv.

Die reine Prognose löst keine Befehle aus. Eine angenommene LPC-Anfrage kann auch eine Simulation sein. Separat bestätigte Begrenzungen, Verlängerungen und Freigaben werden deshalb einzeln gezählt. Der Bericht erfasst keine fremden Automationen oder Eingriffe am Regler. Die Anzeige nutzt die Zeitzone des Browsers. Bis zu 30.000 Einträge je Anlage bleiben höchstens 14 Tage im sichtbaren Journal. Die letzten 200 Betriebsereignisse existieren zusätzlich im lokalen Verlauf. Sicherungen vertraulich behandeln.
