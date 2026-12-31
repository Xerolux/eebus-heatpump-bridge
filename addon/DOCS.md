# EEBUS Heat Pump Bridge · 0.0.10

[Öffne die Bildergalerie mit Einrichtung, Handyansicht und Verlauf](https://xerolux.github.io/eebus-heatpump-bridge/#bilder). Alle Aufnahmen zeigen Beispieldaten.

![EEBUS Bridge im Beobachtungsmodus mit Leistungskurve](https://xerolux.github.io/eebus-heatpump-bridge/screenshots/dashboard.png)

## Was zeigt die Übersicht?

Oben stehen die elektrische Leistung, der Zeitpunkt und die Betriebsart. Im lokalen Lesemodus ist keine SHIP-Verbindung nötig. Erst mit zwei frischen Messungen erscheint die Leistungskurve. Sie zeigt die Leistung als Band aus Minimum und Maximum je Minute aus dem lokalen Journal, mit einer Umschaltung zwischen der letzten Stunde (Standard) und den letzten 24 Stunden. Nur eine Anlage ohne gespeicherte Messwerte fällt auf das Zehn-Minuten-Diagramm aus dem geöffneten Browser zurück. Eine Datenlücke ist kein Messwert von 0 W.

Unter **Signale und Eingriffe → 14 Tage ansehen** stehen Anfragen, Begrenzungen, Verlängerungen und Freigaben. Der Beobachtungsmodus simuliert Grenzen. Nur Bestätigungen der separaten Steuerschnittstelle zählen als Eingriffe. Unter **Kopplung** stehen die Gerätekennungen. **Technik und Wartung** enthält Zertifikat, Protokoll und die Aktionen für Schlüssel und Stopp.

## Wo sind die Einstellungen?

In Home Assistant die Weboberfläche der App öffnen. Unter **Anlage einrichten → Betrieb** zwischen Suche, lokalem Lesen, Beobachten und experimenteller Steuerung wählen. Der Supervisor-Konfigurationsreiter bleibt leer. Im lokalen Lesemodus ist keine SHIP-Kopplung nötig. Für eine Kopplung den SKI des Partners prüfen. Erst die Steuerung benötigt einen separaten Steuerschlüssel.

**Netzsignale haben Vorrang.** Ab 0.0.7 sendet ein lokaler Stopp keinen Freigabebefehl. Die verbleibende HA-Laufzeit gilt weiter. Ohne Erneuerung versucht HA nach fünf Minuten die Freigabe. Für Schutz beim Neuladen iDM Heatpump ab 0.41.1 verwenden. Die Bridge ist ein Laborprojekt ohne Nachweis der Netzkonformität.

## Umzug der Live-Prognose

Ab 0.0.6 beendet die Bridge die Prognoseberechnung auch bei bestehenden Installationen. SHIP, SPINE, LPC und Schlüsselwechsel bleiben getrennt. Alte Wetterdaten im 14-Tage-Rückblick rechtzeitig über „Alte Prognosen exportieren“ sichern. Die Datei enthält private Messwerte.

Den [iDM Predictive Advisor](https://xerolux.github.io/idm-heatpump-hass/docs/de/configuration/#idm-predictive-advisor) ab iDM Heatpump 0.41.1 separat aktivieren und die bisherige Prognosefreigabe entziehen. Frühes Experiment, standardmäßig aus. Nur Beobachtung. Die neue Funktion benötigt keine Bridge.

## Schlüsselwechsel

Auf beiden Seiten bewusst aktivieren. Die App prüft stündlich, ob ein Schlüssel 30 Tage alt ist. Im lokalen Lesemodus lässt sich der Wechsel auch sofort testen. Für externe Zugänge und Steuerschlüssel ist mTLS erforderlich. Bei aktiver Begrenzung wird der Wechsel verschoben. Bei unklarer Bestätigung bleibt die neue Datei bis zur Prüfung getrennt. Bei wiederholten Fehlern Berechtigung widerrufen und neu einrichten. Persönliche Home-Assistant-Tokens werden weder benötigt noch erneuert.


Laborversion für Home Assistant mit Supervisor. Für amd64 und aarch64. Nur im isolierten Testnetz einsetzen. Die App hat Zugriff auf das Hostnetz für mDNS und SHIP. Die Verwaltungsoberfläche erwartet Supervisor-Ingress auf Port 8099. Den Port nicht ins Internet oder LAN freigeben. Updates über den App-Store verwalten. Vor Updates mit Steuerzugriff alle Anlagen stoppen und den Regler prüfen.

## Einrichtung

1. Im App-Store unter Repositories `https://github.com/Xerolux/eebus-heatpump-bridge` eintragen. App installieren, starten und die Weboberfläche als Administrator öffnen. Für den lokalen Build werden GitHub, Container- und Paketquellen benötigt.
2. Pro Pumpe einen kurzen Namen mit Kleinbuchstaben, eine eigene freie Portnummer ab 1024 und die LAN-Schnittstelle des Hosts angeben. Bei fehlender Erkennung Schnittstellenname und Multicast im selben Netz prüfen. Mit „Geräte suchen“ starten. Der Suchmodus verwendet eine Simulation ohne HA-Zugriff.
3. Den eigenen SKI an der Gegenstelle und deren SKI am Gerät vergleichen. Vorschläge allein begründen kein Vertrauen. Den passenden Vorschlag auswählen, die Suche stoppen und den gleichen Anlagennamen verwenden. „SHIP-Identität zurücksetzen“ ist nur im ausgeschalteten Zustand verfügbar und erfordert erneute Kopplung.
4. In iDM Heatpump 0.40.0 unter den Optionen für Lesezugriff die Diagnose aktivieren und einen separaten Leseschlüssel erstellen. HA-Ursprung mit direktem HTTPS, Eintrags-ID, Leseschlüssel und geprüften Peer eintragen. Bei eigener Server-CA das öffentliche PEM-Zertifikat angeben. Beobachtung starten. Die Vorprüfung liest die Leistung. Erst weitergehen, wenn die Messung frisch ist und SHIP, Heartbeat und LPC plausibel sind.
5. Für gegenseitiges TLS zuerst die öffentliche Client-CA der Anlage aus der App als `client-ca.pem` zusammen mit `server.pem` und `server.key` im HA-Verzeichnis `/config/bridge_tls/ENTRY_ID/` ablegen. In der Integration den separaten TLS-Port wählen und per Firewall schützen. In der App den Port in der Adresse verwenden und das Client-Zertifikat einschalten. Das Client-Schlüsselpaar wird innerhalb der letzten sieben Tage seiner 30-tägigen Gültigkeit automatisch ersetzt. Die lokale CA gilt fünf Jahre. CA und SHIP-Identität separat manuell wechseln. Private Schlüssel und Sicherungen von /data schützen.
6. Nur für beaufsichtigte Versuche die Beobachtung stoppen. In der Integration die feste Quell-IP, Obergrenze und optional Untergrenze freigeben. In der App nochmals dieselben Werte und zwei verschiedene Schlüssel eintragen. Eine Untergrenze von null erlaubt nur den festen Wert. Die Eingabe 4108 aktiviert die Steuerung für die Sitzung. Der Start prüft per GET beide Schlüssel, die vereinbarte Grenze und eine freie HA-Lease. Das ist keine physische Prüfung. Bei aktiver Begrenzung vor einem anderen Wert zuerst freigeben.
7. Ein niedriger Wert kann den Verdichter stoppen. Bei Verbindungsverlust kann die Begrenzung bestehen bleiben. Im Zweifel die HA-Steuerberechtigung widerrufen, Register 4108 und die unabhängige Messung lokal prüfen. Die App löscht beim Stoppen die API-Schlüssel. Die Steuerung startet nach einem App-Neustart nicht automatisch. Die Beobachtung kann sich automatisch wieder verbinden. Die letzten 200 Ereignisse pro Anlage bleiben lokal erhalten.

## Wärmeplanung und Grenzen

Die Weboberfläche vergleicht zwei manuell befüllte Stundenfenster. Sie berücksichtigt Tarif, PV, verfügbare Batterie, Hauslast, AC THOR, Wärmebedarf und Speicher, Außen- und Frostgrenze, Warmwasser, Verdichterzeiten, bivalente Stufe und LPC. Sie nimmt gleiche elektrische Last in beiden Fenstern an und berechnet nur Bezugskosten. Keine automatische Vorwärmung oder Steuerung des AC THOR. Bei Störung, Abtauung oder Mindestzeit wird keine Verschiebung empfohlen.

Der Vergleich verwendet die gemeldete WP-Leistung. Der bivalente Heizstab braucht eine eigene Funktionsprüfung mit Gesamtzähler. Der unabhängige AC THOR gehört nicht zum iDM-Regelpfad. Es gibt keine Bestätigung für den Betrieb mit einer Netzbetreiber-Steuerbox.


## 14 Tage im Rückblick

Über „14 Tage ansehen“ einen Tag und einen Ereignistyp auswählen. Die Stundenleiste zeigt die Ortszeit des Browsers. Alte Prognosen stehen nur bei vorhandenen Daten im Archiv.

Die reine Prognose löst keine Befehle aus. Eine angenommene LPC-Anfrage kann auch eine Simulation sein. Separat bestätigte Begrenzungen, Verlängerungen und Freigaben werden deshalb einzeln gezählt. Der Bericht erfasst keine fremden Automationen oder Eingriffe am Regler. Die Anzeige nutzt die Zeitzone des Browsers. Bis zu 30.000 Einträge je Anlage bleiben höchstens 14 Tage im sichtbaren Journal. Die letzten 200 Betriebsereignisse existieren zusätzlich im lokalen Verlauf. Sicherungen vertraulich behandeln.
