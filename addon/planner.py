"""Local scenario ranking. Never communicates with a device."""

import math


def plan(data):
    def number(key, low=0, high=100000):
        value = float(data[key])
        if not math.isfinite(value) or not low <= value <= high:
            raise ValueError(key)
        return value

    if data.get("defrost") or data.get("fault"):
        return "Abtauung oder Störung • keine Verschiebung empfehlen"
    remaining = max(0, number("minimum", 0, 1440) - number("elapsed", 0, 1440))
    if remaining:
        return f"Mindestzeit abwarten • noch {math.ceil(remaining)} min"
    hp = number("pump", 1)
    heater = number("bivalent")
    if data.get("limited") and hp + heater > number("cap"):
        return "Keine Zusatzlast • WP und bivalente Stufe gegen LPC prüfen"
    if number("demand") == 0 and not data.get("dhw"):
        return "Kein Wärmebedarf gemeldet"
    scores = []
    for slot in ("now", "later"):
        free = number("pv" + slot) + number("battery" + slot) - number("base" + slot) - number("thor" + slot)
        draw = max(0, hp + heater - max(0, free))
        price = number("price" + slot, -500, 500)
        # Compare one hour at equal electrical demand. No assumed COP curve.
        scores.append((draw * price / 1000, draw))
    if (
        data.get("dhw")
        or number("outside", -60, 60) <= number("frost", -60, 60)
        or number("demand") >= number("buffer")
    ):
        return "Wärmebedarf hat Vorrang • Zeitplan der Regelung beibehalten"
    best = int(scores[1][0] < scores[0][0])
    action = (
        "Späteres Zeitfenster prüfen"
        if best
        else "Jetzt Vorwärmen prüfen"
        if scores[0][1] == 0
        else "Aktuelles Zeitfenster bevorzugen"
    )
    return f"{action} • Netzbezug jetzt / später {scores[0][1]:.0f} / {scores[1][1]:.0f} W • Kosten {scores[0][0]:.1f} / {scores[1][0]:.1f} ct pro Stunde"
