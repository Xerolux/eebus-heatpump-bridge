# EEBUS Heat Pump Bridge · 0.0.5

## Live-Prognose · standardmäßig aus

**Sehr frühe experimentelle Entwicklung.** Messungen können fehlen oder verzögert sein. Wolken und Temperaturen sind keine Vorhersage des PV-Ertrags. Die Einschätzung kann falsch sein. Sie darf keine Schaltung auslösen. Die Prognose ändert weder Sollwerte noch Heizpläne. Sie ist im Modus für Register 4108 gesperrt.

1. In iDM Heatpump 0.40.1 im Lesemenü Wetter in °C und die gewünschten Quellen angeben. Datenweitergabe ausdrücklich bestätigen. Pro Schlüssel nur eine App. Netzexport, PV, Batterieentladung, bivalenter Heizstab und AC THOR benötigen W oder kW. Ladestand in Prozent, Verdichterlaufzeit in Minuten, Warmwassergerät und Summenstörung separat auswählen.
2. In der App „iDM lokal lesen“ wählen. Nur auf demselben Host ist `http://127.0.0.1:8123` als Leseadresse möglich. Sonst HTTPS verwenden. Eintrags-ID und Leseschlüssel eintragen. Das Formular mit der Warnung lesen, aktiv zustimmen und PROGNOSE eingeben. Die App bewertet alle 15 Minuten bis zu 24 Stunden nach Temperatur, Bewölkung und optional vollständigem Stundentarif. Aktuelle Verbrauchsdaten werden separat geprüft. Messwerte ohne Meldung seit 15 Minuten fehlen bewusst. Fehlende Werte sind keine Nullen.
3. Über „Live-Prognose deaktivieren“ stoppen. Für vollständigen Widerruf die Freigabe in der Integration entfernen. Lokale Verlaufseinträge bleiben bis zur Verdrängung erhalten.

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

Über „14 Tage · Prognose und tatsächliche Eingriffe“ in der Anlagenkarte einen Tag auswählen. Die Stundenleiste zeigt vollständige, lückenhafte und fehlende Berechnungen. Einträge aufklappen, um Messwerte, Wetterfenster, Tarifverfügbarkeit und die Begründung zu sehen. Wetterfenster sind Modellschätzungen. Aus fehlenden Daten lassen sich weder Stillstand noch Einsparungen ableiten.

Die reine Prognose löst keine Befehle aus. Eine angenommene LPC-Anfrage kann auch eine Simulation sein. Separat bestätigte Begrenzungen, Verlängerungen und Freigaben werden deshalb einzeln gezählt. Der Bericht erfasst keine fremden Automationen oder Eingriffe am Regler. Die Anzeige nutzt die Zeitzone des Browsers. Bis zu 30.000 Einträge je Anlage bleiben höchstens 14 Tage im sichtbaren Journal. Die letzten 200 Betriebsereignisse existieren zusätzlich im lokalen Verlauf. Sicherungen vertraulich behandeln.
