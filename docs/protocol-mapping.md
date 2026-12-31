# EEBUS-Protokollmatrix (M0)

Normative Basis ist das hochgeladene ITPCM-PDF V1.0.0 mit Deckblattdatum 16. Juli 2026 (SHA-256 `c3d7b117924a58364c44d4d6f7c86b0336b0e27b2eb651e4397da25f268f9601`). § 3.1.1 nennt **SPINE Protocol und Resources 1.3.0** und **SHIP 1.0.1**. Das geprüfte SPINE-Finalpaket (Readme vom 31. August 2023, SHA-256 `06da67d2609ea7931f818e6961a7a944c1d4778ed5a7826ca977cc6e0f08f792`) enthält beide Spezifikationen in V1.3.0, XSDs und XML-Beispiele. Die SHIP-Basis ist das Paket V1.0.1 mit Deckblattdatum 4. November 2019 (ZIP-SHA-256 `a2db4ab65a3e1d307eb634dbe7fcf0c97e3a596c06bbdfec2ed05a9d11153046`). V1.1.0 dient als Vergleich.

| Prüfgegenstand | Referenz | Implementierungsstand | Geplanter Nachweis |
| --- | --- | --- | --- |
| Lokale Discovery | SHIP 1.0.1 §§ 4, 7 | mDNS/DNS-SD mit Dienstname `ship`. Bibliothekskandidat `service/service.go` und ship-go. | Ankündigung und Erkennung mit unabhängigem Peer prüfen |
| Registrierung und Wiederverbindung | SHIP 1.0.1 §§ 5–6 | Wiederverbindung basiert auf bestehendem Vertrauen und ist vom Registrierungsflag unabhängig. Persistenzadapter der Bridge offen. | Explizite Erstregistrierung, Trust über Neustart, Reconnect bei deaktivierter Registrierung und Ablehnung unbekannter Peers |
| TLS, Identität und Zertifikate | SHIP 1.0.1 §§ 9, 12 | Beidseitige Zertifikatsprüfung. Abdeckung des Zertifikatswechsels in ship-go bleibt zu prüfen. | Autorisierter Peer, fremdes Zertifikat und Wechsel des Schlüsselmaterials |
| WebSocket und SHIP-Nachrichten | SHIP 1.0.1 §§ 10–11, 13–14 und Transferprotokoll-XSD | WebSocket-Handshake, Framing, Keepalive und SHIP-Nachrichtenaustausch über den Stack geplant. | Kompatibler Handshake, Verbindungsverlust und erneuter Austausch mit unabhängigem Peer |
| Use-Case-Discovery und Rollen | ITPCM §§ 2.3, 3.1.2, 3.2.1–3.2.2 | Bridge meldet `EnergyConsumer` mit Entität `HeatPumpAppliance`. Gegenstelle meldet `CEM`. Use-Case-Name `incentiveTableBasedPowerConsumptionManagement`, Version `1.0.0`. Pro Consumer ist ein CEM zulässig. | Richtige Ankündigung, inkompatible Rollen und konkurrierenden CEM prüfen |
| Vorbereitung | ITPCM § 3.3 | Detailed Discovery, Binding und Subscription vor den jeweiligen Szenarioabläufen. | Erneute Einrichtung nach Reconnect und unabhängige Tests mit variierter Nachrichtenreihenfolge gemäß § 3.1.7 |
| 1 – Verhandlungsoptionen | ITPCM §§ 2.4.1, 3.4.1, Tabellen 1/2/8 | Pflicht auf beiden Seiten. Der lesbare Optionsserver in `internal/eebus/itpcm_options.go` stellt Optionen und Timeouts über `deviceConfigurationKeyValueDescriptionListData` und `deviceConfigurationKeyValueListData` bereit. | Initiales Lesen und Änderungsbenachrichtigung |
| 2 – Verbindliche Aushandlung | ITPCM §§ 2.4.2, 3.4.2, Tabellen 8–13 | Pflicht auf beiden Seiten. Bridge initiiert die Anfrage, öffnet das Schreibfenster und wartet auf eine gültige verbindliche Tabelle. Sie schließt das Fenster und aktualisiert den verbindlichen Plan bei Erfolg. Bei Timeout wechselt sie in autonome Betriebsweise und stößt die Aushandlung erneut an. | Gültiges Update, ungültige oder verspätete Write-Anfrage, Timeout, Sperrfrist für Szenario 4 und erneute Aushandlung |
| 3 – Vorläufige Aushandlung | ITPCM §§ 2.4.3, 3.4.3 | Auf beiden Seiten optional. Vorläufige Planung für die erste Bridge-Version zurückgestellt. | Bei späterer Unterstützung Abbruch, Simulationsgrenzen und Vorrang von Szenario 2 prüfen |
| 4 – Unaufgeforderte verbindliche Tabelle | ITPCM §§ 2.4.4, 3.4.4 | Pflicht für die Bridge, optional für den CEM. Die Bridge öffnet das Schreibfenster außerhalb von Szenario 2 und nach dessen Sperrfrist. Der Eingang allein ändert den verbindlichen Plan nicht. | Schreibzugriff mit und ohne Freigabe, Sperrfrist und unveränderter Plan nach direktem Empfang |
| 5 – Unaufgefordertes verbindliches Planupdate | ITPCM §§ 2.4.5, 3.4.5 | Optional für die Bridge, Pflicht für den CEM. Für die erste Bridge-Version zurückgestellt. | Bei späterer Unterstützung Fehlerzustand aus Szenario 2, gültige ältere Anreize und erhebliche Planabweichung prüfen |
| Tabellen und Leistungskurven | ITPCM § 3.2.1.2, Tabellen 8–13 und Anhang A | Bridge ist SPINE-Server für `IncentiveTable` und `TimeSeries`. CEM schreibt freigegebene `incentiveTableDescriptionData` und `incentiveTableData`. Bridge liefert `incentiveTableConstraintsData`, `timeSeriesDescriptionListData` und `timeSeriesListData` entsprechend der vorgeschriebenen Operationen. | Voll- und Teiloperationen, Selektoren, Freigabe, UTC-Zeitfenster, Einheiten und Result-Quittungen anhand der Tabellen und Beispiele prüfen |
| Abhängigkeiten | ITPCM §§ 2.5–2.6 | Monitoring of Power Consumption (MPC) wird für beide Seiten empfohlen. Bridge wäre dabei Monitored Unit. § 2.6 nennt keine weiteren Voraussetzungen. | MPC bei Umsetzung mit separater Spezifikation und Messwertprüfung abnehmen |

[Geprüfter Stack-Quellstand](https://github.com/enbility/eebus-go/tree/425d52f60c55fe20ad9e0dbdbc55ffafbb49366a)

## SHIP-Stack-Abgleich

SHIP 1.0.1 §§ 7, 10.2 und 13.4 decken Discovery, WebSocket-Subprotokoll und SHIP-Handshake ab. Der geprüfte ship-go-Stand bietet `_ship._tcp` (`mdns/types.go`), das Subprotokoll `ship` (`api/websocket.go`) sowie Handshake-Version 1.0 (`ship/hs_prot.go`). Die Handshake-Version ist ein eigener Protokollwert. Der XSD-Vergleich zeigt zusätzliche Nachrichten für den Schlüsselmaterialwechsel in 1.1.0. Die ITPCM-Basis verwendet die Abläufe und das XSD von 1.0.1. Der lokale Transporttest in `internal/eebus/node_test.go` prüft mDNS, die Ablehnung ohne Freigabe, manuelles Pairing über SKI, SPINE Detailed Discovery und Reconnect nach einem Neustart. Beide Endpunkte verwenden denselben Stack. Die Abnahme gegen einen unabhängigen 1.0.1-Peer bleibt offen.

## SPINE-Stack-Abgleich

| SPINE 1.3.0 | Vorhandener Code im geprüften Stack | Arbeit für die Bridge |
| --- | --- | --- |
| Protocol § 7.5, Use-Case-Discovery | `spine-go/spine/const.go` deklariert 1.3.0. `model/usecaseinformation.go` und `model/commondatatypes.go` enthalten ITPCM, beide Rollen und `HeatPumpAppliance`. `spine/entity_local.go` bietet `AddUseCaseSupport`. | Rolle, Szenarien 1/2/4 und die Entität registrieren. Discovery am Peer prüfen. |
| Protocol §§ 7.3–7.4, Binding und Subscription | `spine-go/spine/nodemanagement_binding.go`, `nodemanagement_subscription.go` und die jeweiligen Manager | ITPCM-Feature-Paare aus § 3.3 konfigurieren und Wiederaufbau nach Verbindungsabbruch prüfen. |
| Resources §§ 4.3.7, 4.3.14, 4.3.31 und §§ 5.2.1, 5.3.8, 5.3.29 | `spine-go/spine/function_data_factory.go` registriert alle sieben Funktionsdatentypen aus ITPCM-Tabelle 8. Die vier ITPCM-Konfigurationsschlüssel stimmen im XSD und in `model/deviceconfiguration.go` überein. eebus-go hat eine DeviceConfiguration-Serverhilfe und Client-Hilfen für IncentiveTable und TimeSeries. | Lokale Server-Features für IncentiveTable und TimeSeries ergänzen und ITPCM-spezifische Werte, Zugriffsrechte und Zustandsübergänge implementieren. |
| Protocol § 5.3.4 und Resources § 3.6, Restricted Function Exchange | `spine-go/spine/feature_local.go` bietet Funktionsregistrierung, Write-Approval und Weitergabe von Filtern an die Datenverarbeitung. | Der gepinnte Stack meldet für `IncentiveTableDescriptionDataType` und `IncentiveTableDataType` jeweils `SupportsPartialWrite() == false`. Ohne ITPCM-spezifische Erweiterung weist `FunctionData.UpdateData` diese Pflichtoperationen ab. Die Bridge rekonstruiert Kandidaten für beide Typen in `internal/eebus/itpcm_partial.go`. Der lokale IncentiveTable-Server verarbeitet Kandidaten mit eigener Validierung und prüft zusätzlich zur SPINE-Bindung die konfigurierte CEM-SKI und das Schreibfenster. |

Der Abgleich bestätigt die Typen und Rückrufpunkte im Quellcode. Das Verhalten der Bridge mit einem unabhängigen Peer bleibt zu testen.

## Weitere geprüfte Anhänge

| Anhang | Beitrag zu M0 |
| --- | --- |
| HVAC Temperature Use Cases 1.0.0 | Sechs Spezifikationen zur Überwachung und Konfiguration von Warmwasser-, Raum- und Außentemperaturen. Kandidaten für spätere Zusatzfunktionen. |
| HVAC System Function Use Cases 1.0.0 | Sechs Spezifikationen zur Überwachung und Konfiguration von Raumheizung, Raumkühlung und Warmwasserfunktionen. Kandidaten für spätere Zusatzfunktionen. |
| Optimization of Self Consumption by Heat Pump Compressor Flexibility 1.0.0 | Beschreibt in §§ 2.5.1–2.5.2 und §§ 3.4.1–3.4.2 einen eigenen Ablauf zur Überwachung und Steuerung der Verdichterflexibilität. |
| Node Identification 1.0.0 | Beschreibt eigene Discovery-Regeln in § 3.1.2 und verweist in § 3.1.1 auf SPINE Protocol Specification 1.1.0. Die Referenz gilt für diesen Use Case. |

ITPCM § 2.5 führt MPC als empfohlenen Use Case auf. Die vier ergänzenden Anhänge bleiben eigenständige Use Cases.

## Implementierungsstand im lokalen Dienst

- `internal/eebus/itpcm_options.go` stellt Verhandlungsoptionen auf der Wärmepumpenentität bereit.
- `internal/eebus/itpcm_server.go` registriert IncentiveTable und TimeSeries. Der Server führt gebundene Schreibzugriffe der konfigurierten Gegenstelle durch die Zustands- und Tabellenprüfung. Die lokal getesteten Basisszenarien sind angeforderte und unaufgeforderte Tabellen, Ablehnung ungültiger Nutzdaten und Ausgabe eines verbindlichen Leistungsplans. A time period the stack cannot parse reaches the server as a zero duration and is outside the tested profile.
- `internal/eebus/itpcm_partial.go` rekonstruiert Partial- und Delete-Add-Schreibvorgänge. `itpcm_slots.go` und `itpcm_validate.go` prüfen Zeitfenster, Tiers, Anreizwerte, Leistungsgrenzen und Einheiten.
- `internal/eebus/itpcm_simulation.go` rechnet marginale Preise der Leistungstiers auf Viertelstundenkosten um. Der lokale Planer verschiebt Energie im konfigurierten Simulationsspeicher. Im HA-Beobachtungsmodus wird ausschließlich eine Baseline aus einer frischen Zustandsmeldung angeboten.
- Weitere Filterkombinationen, Peer-Kompatibilität, reale Messwertalter und schreibende IDM-Freigabe bleiben offen. Der lokale Test ruft den SPINE-Write-Handler mit einer simulierten Gegenstelle auf und prüft auch die Erfolgsquittungen. Eine unabhängige Implementierung hat die Nachrichtensequenzen noch nicht abgenommen.

Der netzwerkbasierte Test `TestITPCMTestCEM` ergänzt den direkten Handler-Test. Er verwendet zwei SHIP-Identitäten und sendet echte SPINE-Call- und Write-Nachrichten, prüft deren Result-Quittungen und liest die verbindliche TimeSeries zurück. Die CEM-Gegenstelle ist als `cmd/itpcm-test-hems` separat startbar. Beide Seiten verwenden eebus-go.
