# EEBUS Heat Pump Bridge

[English installation guide](docs/install.en.md)

[![CI](https://github.com/Xerolux/eebus-heatpump-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Xerolux/eebus-heatpump-bridge/actions/workflows/ci.yml) · [MIT](LICENSE) · [Diskussionen](https://github.com/Xerolux/eebus-heatpump-bridge/discussions) · [IDM Heatpump](https://github.com/Xerolux/idm-heatpump-hass)

Die lokale Bridge verbindet die iDM-Leistungsmessung mit einem Energiemanagementsystem. ITPCM plant den Verbrauch anhand von Tarifen. Mit [LPC](docs/lpc.md) lässt sich eine Leistungsbegrenzung für §14a-Szenarien im Simulator testen.

> [!WARNING]
> Nur im isolierten Testnetz mit einem Test-Energy-Guard koppeln. Eine LPC-Bestätigung gilt ausschließlich für die Simulation. Die Bridge steuert keine reale Wärmepumpe und ist keine geprüfte §14a-Lösung.

Die aktuelle Version startet im Beobachtungsmodus mit einem Simulator. Sie erfasst periodisch einen konfigurierten Leistungswert und schreibt strukturierte Diagnosemeldungen nach stdout.

## 0.0.1 · Vorabversion für das Labor

[Download und Prüfsummen](https://github.com/Xerolux/eebus-heatpump-bridge/releases/tag/v0.0.1) · [Projektseite](https://xerolux.github.io/eebus-heatpump-bridge/) · [Änderungen](CHANGELOG.md)

Für Linux x86-64 das Paket `amd64`, für 64-Bit-ARM das Paket `arm64` und jeweils `SHA256SUMS` herunterladen. Im Downloadverzeichnis ausführen, bei ARM64 den Namen anpassen.

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf eebus-heatpump-bridge-0.0.1-linux-amd64.tar.gz
cd eebus-heatpump-bridge-0.0.1-linux-amd64
./bridge -config config.example.yaml -once
```

Nur bei erfolgreicher Prüfsumme fortfahren. Erwartet wird eine simulierte Messung von 1500 W. Das Paket läuft als eigener Prozess. Eine Installation über den Home Assistant App Store ist nicht enthalten. Die lokale API für iDM-Messwerte setzt eine kompatible Gegenstelle voraus. Für die HA-Standardinstallation den [HA-Lesezugriff](docs/install.en.md) verwenden. Netzwerk-PIN und Fachmanncode gehören weder in die Bridge noch in die Konfiguration.

## LPC mit iDM-Messwerten prüfen

Im [Beobachtungsmodus für LPC](docs/lpc.md#compare-a-trial-ceiling-with-idm-observations) vergleicht die Bridge eine Testvorgabe mit neuen iDM-Messwerten. Bei 4.090 W Messwert und 3.200 W Vorgabe zeigt sie 890 W Überschreitung. Den Schlüssel liest sie bei jeder Anfrage neu. Bei einem Fehler wird der Vergleich ungültig. Die Bridge schreibt keine Register.

Der [HA-Labortest](lab/README.md) prüft zusätzlich Rücklesen, Wiederholung und Freigabe mit einem lokalen Modbus-Testserver. Er benötigt keine echte Wärmepumpe.

## LPC-Status

Die optionale [JSON-Statusdatei](docs/lpc.md) zeigt den letzten Heartbeat, das wirksame Limit und die Frist. Die Kennzeichnung `simulated: true` bleibt immer gesetzt. Home Assistant darf die Datei im Testsystem nur lesen. Bei mehr als fünf Sekunden alten Daten ist der Zustand unbekannt.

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

> Für diese Bridge nur den experimentellen **Leseschlüssel** verwenden. Der separate Steuerschlüssel gehört nicht in die Bridge. Die lokale Schnittstelle wurde mit [HA-PR #749](https://github.com/Xerolux/idm-heatpump-hass/pull/749) in den Entwicklungszweig übernommen. Die stabile HA-Integration 0.38.0 enthält diesen Menüpunkt nicht. Verwende dort [Home Assistant im Beobachtungsmodus](#home-assistant-im-beobachtungsmodus). Ein Fachmanncode oder eine Netzwerk-PIN ersetzt weder den HA-Token noch den iDM-Schlüssel.

Nur für Testinstallationen mit dieser Schnittstelle gilt der folgende Ablauf.

In der IDM-Integration unter **Konfigurieren → Experimentell · EEBUS lesen** den angezeigten Schlüssel und die Anlagen-ID übernehmen. Zum Aktivieren oder Ersetzen des Schlüssels das Kontrollkästchen aktivieren und speichern. Zum Widerrufen ohne Häkchen speichern. Pro IDM-Anlage ist ein Schlüssel aktiv.

Den Schlüssel in einer privaten Datei ablegen und `idm_bridge` als einzige Datenquelle in der Bridge-YAML konfigurieren. Die Schlüsseldatei und die Anlagen-ID aus dem Einstellungsdialog verwenden. Der neue Zugang liefert ausschließlich den letzten verfügbaren elektrischen Leistungswert aus dem IDM-Coordinator. Im LAN ist HTTPS erforderlich. HTTP ist für die lokale Loopback-Verbindung vorgesehen.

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
