# HSP-Weather

Wetter-Plugin für [HomeSphere](https://github.com/Code-Sphere-Development/HomeSphere): aktuelles Wetter und Vorhersage für den eigenen
Standort und beliebige weitere Orte, als Geräte mit Sensoren für Automationen und mit den Daten für das Wetter-Widget der Dashboards.

Datenquelle ist **[Open-Meteo.com](https://open-meteo.com/)** (kostenlos, ohne API-Schlüssel, Daten unter
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), Quellenangabe wird im Widget und auf der Plugin-Seite angezeigt).
Wahlweise das ICON-Modell des Deutschen Wetterdienstes (DWD), das Open-Meteo bereitstellt (siehe Einstellungen).

## Was das Plugin liefert

Je Ort ein Gerät **Wetter** mit:

- `weather` (Sensor): Zustand (`clear`, `partly_cloudy`, `cloudy`, `fog`, `drizzle`, `rain`, `heavy_rain`, `freezing_rain`, `snow`,
  `sleet`, `showers`, `snow_showers`, `thunderstorm`, `hail`, `windy`, `unknown`) mit den Werten Temperatur, gefühlte Temperatur,
  Luftfeuchte, Wind, Böen, Windrichtung, Luftdruck, Niederschlag, UV-Index, Tag/Nacht und Zeitstempel. Attribute: `weather_contract: 1`,
  `value_labels`, `forecast_daily` (bis 7 Tage), `forecast_hourly` (nächste 24 Stunden), `location_name`, `attribution`. Das ist der
  Vertrag, auf den sich das Wetter-Widget stützt.
- Einzelne Sensoren für Automationen: Temperatur, gefühlte Temperatur, Luftfeuchte, Wind, Böen, Luftdruck, Niederschlag, UV-Index,
  Regenwahrscheinlichkeit heute, Höchst- und Tiefsttemperatur heute, Windrichtung (Einheiten °C, %, km/h, hPa, mm, °) sowie Sonnenaufgang
  und Sonnenuntergang heute (Zeitstempel).
- Drei Binärsensoren: **Tag** (Sonne über dem Horizont), **Regen in der nächsten Stunde** (es regnet jetzt oder die nächste Stunde bringt mindestens 0,1 mm) und
  **Frost heute Nacht** (unter 0 °C in einer noch nicht vergangenen Stunde zwischen 18 und 8 Uhr Ortszeit).

Namen und Zustandstexte folgen der Systemsprache (Deutsch/Englisch). Ist Open-Meteo nicht erreichbar, melden alle Fähigkeiten
„nicht verfügbar“ mit Grund; das Log bekommt nur eine Warnung je Wechsel, nicht je Abfrage.

## Orte hinzufügen

Über **Gerät hinzufügen → Wetter für einen Ort hinzufügen**: Ortsnamen eingeben, **Suchen**, den Treffer wählen. Die Suche nutzt die
Geocoding-Schnittstelle von Open-Meteo. Koordinaten muss niemand kennen; nur wenn die Suche einen Ort nicht findet, gibt es unter
„Weitere Angaben (optional)“ ein Feld für Name und Koordinaten.

- Der **Standort von HomeSphere** (Einstellungen) wird automatisch als Gerät „Zuhause“ angezeigt (das Plugin deklariert `needs: [location]`)
  und folgt Änderungen sofort. Ohne eingetragenen Standort gibt es dieses Gerät nicht; in den Plugin-Einstellungen lässt es sich abschalten.
- Weitere Orte beliebig viele (bis 20), ein Gerät je Ort. Ein Ort lässt sich nicht doppelt anlegen (gleiche Koordinaten auf etwa 100 m).
- Die **Übersichtsseite** (Verwaltung → Erweiterungen → Plugins → Wetter) listet alle Orte nach Name sortiert mit Region, Koordinaten,
  Zustand der Abfrage und **Entfernen**.
- Die Orte stehen im Datenverzeichnis des Plugins in `places.json` (atomar geschrieben, Rechte `0600`) und überstehen Neustarts und Updates.

Die Seiten funktionieren in der abgeschotteten Ansicht, in der HomeSphere Plugins aus GitHub zeigt (kein Formular-Versand, keine eigenen
Abrufe; Texte und Aktionen laufen über die Schnittstelle von HomeSphere).

## Einstellungen

- `source`: `open_meteo` (Standard, bestes Modell je Ort) oder `dwd` (ICON des Deutschen Wetterdienstes über Open-Meteo; für Orte außerhalb
  des Modellgebiets werden die Werte gröber oder fehlen, Fehlendes erscheint als „unbekannt“).
- `use_home_location`: Wetter am HomeSphere-Standort anzeigen (Standard an).
- `current_minutes`: Abfrage des aktuellen Wetters, 10–120, Standard **15**.
- `forecast_minutes`: Abfrage der Vorhersage, 30–720, Standard **60**. Die Vorhersage wird außerdem neu geholt, sobald sie den heutigen
  Tag nicht mehr abdeckt.

Die Einstellungen gelten sofort. Eine ungültige Fassung wird abgelehnt, die laufende bleibt.

## Nutzungsbedingungen von Open-Meteo

Die kostenlose Schnittstelle ist **nur für nicht kommerzielle Nutzung** gedacht und verlangt die Quellenangabe (CC BY 4.0), die das
Plugin mitliefert. Die Abfragen sind sparsam: ein Aufruf alle 15 Minuten je Ort (nur aktuelles Wetter), einer pro Stunde mit Vorhersage;
die unteren Grenzen sind 10 und 30 Minuten. Die Anfragen tragen den User-Agent `HomeSphere-Weather/<Version>` ohne personenbezogene Daten;
übertragen werden nur Koordinaten (auf vier Nachkommastellen) und bei der Suche der eingegebene Ortsname. Wer das Plugin geschäftlich nutzt,
braucht einen eigenen Open-Meteo-Zugang.

## Was geprüft ist und was nicht

- Geprüft (automatische Tests gegen lokale Nachbildungen, **nie gegen die echte API**): Umrechnung der WMO-Wettercodes, Auslesen von
  aktuellem Wetter, Tages- und Stundenvorhersage, Einheiten, jeder Schlüssel des Wetter-Vertrags, Ortssuche, Hinzufügen/Entfernen/
  Speichern, Standort vom Kern, Fehlerfälle und „nicht verfügbar“, Regeln der Seite für die abgeschottete Ansicht.
- **Nicht** gegen die echte Open-Meteo-Schnittstelle getestet: das Antwortformat ist aus deren Dokumentation übernommen. Weicht die
  Wirklichkeit ab (z. B. andere Felder beim DWD-Modell), zeigt sich das als „unbekannt“ oder als nicht verfügbar.
- WMO kennt keinen Schneeregen-Code: die Bedingung `sleet` wird derzeit nie erzeugt. `windy` entsteht aus klarem bis bewölktem Himmel ab
  40 km/h (aktuell) bzw. 50 km/h (Tagesmaximum).
- Fehlt ein Wert in der Antwort, steht im Zustand `null` (der Einzelsensor ist dann „unbekannt“).

## Docker

Das Plugin braucht nur ausgehenden HTTPS-Zugriff auf `api.open-meteo.com` und `geocoding-api.open-meteo.com`, kein Host-Netzwerk.

## Installation

In HomeSphere: Verwaltung → Erweiterungen → Plugins → **Von GitHub installieren**, Repository `HSP-Weather`.

## Entwicklung

```
make build                # baut plugin/plugin-weather
make test                 # go test ./...
make check SMARTHOME=…    # prüft das Paket mit `smarthome market pack`
make package              # Pakete für linux/amd64 und linux/arm64
```

Releases entstehen bei einem Tag `v<Version>` (gleich der Version in `plugin/plugin.yaml`) über `.github/workflows/release.yml`, gebaut
gegen den festen HomeSphere-Stand `v0.8.4`.
